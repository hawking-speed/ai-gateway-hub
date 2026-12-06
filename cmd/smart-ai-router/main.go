package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	defaultBrowserUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/133.0.0.0 Safari/537.36"
	probeInterval    = 4 * time.Second
	probeTimeout     = 1500 * time.Millisecond
	lanFailThreshold = 3 // require 3 consecutive probe failures (~12s) before switching LAN -> Cloudflare
	maxRetryBodySize = 32 << 20
	headerTimeout    = 30 * time.Minute
)

type smartProxy struct {
	cfg          routeConfig
	lanURL       *url.URL
	wanURL       *url.URL
	lanTransport *http.Transport
	wanTransport *http.Transport
	lanProxy     *httputil.ReverseProxy
	wanProxy     *httputil.ReverseProxy
	dashboard    *dashboardProxy
	lanHealthy   atomic.Bool
	lanFailCount atomic.Int32
	lanRTTMs     atomic.Int64
	lastCheck    atomic.Int64
}

func newSmartProxy(cfg routeConfig) *smartProxy {
	lanURL, err := url.Parse(cfg.LANTarget)
	if err != nil {
		log.Fatalf("[%s] invalid LAN URL: %v", cfg.Name, err)
	}
	wanURL, err := url.Parse(cfg.WANTarget)
	if err != nil {
		log.Fatalf("[%s] invalid WAN URL: %v", cfg.Name, err)
	}

	sp := &smartProxy{
		cfg:    cfg,
		lanURL: lanURL,
		wanURL: wanURL,
	}

	lanTransport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   2 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   64,
		IdleConnTimeout:       120 * time.Second,
		ResponseHeaderTimeout: headerTimeout,
	}

	wanTransport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   64,
		IdleConnTimeout:       120 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: headerTimeout,
		ForceAttemptHTTP2:     true,
	}
	sp.lanTransport = lanTransport
	sp.wanTransport = wanTransport

	sp.lanProxy = httputil.NewSingleHostReverseProxy(lanURL)
	sp.lanProxy.FlushInterval = -1
	sp.lanProxy.Transport = lanTransport
	origLANDirector := sp.lanProxy.Director
	sp.lanProxy.Director = func(req *http.Request) {
		origLANDirector(req)
		req.Host = lanURL.Host
	}
	sp.lanProxy.ModifyResponse = func(resp *http.Response) error {
		resp.Header.Set("X-Route-Mode", "lan-direct")
		return nil
	}

	sp.wanProxy = httputil.NewSingleHostReverseProxy(wanURL)
	sp.wanProxy.FlushInterval = -1
	sp.wanProxy.Transport = wanTransport
	origWANDirector := sp.wanProxy.Director
	sp.wanProxy.Director = func(req *http.Request) {
		origWANDirector(req)
		req.Host = wanURL.Host
		ua := req.Header.Get("User-Agent")
		if ua == "" || strings.HasPrefix(ua, "Python") || strings.HasPrefix(ua, "Go-http-client") {
			req.Header.Set("User-Agent", defaultBrowserUA)
		}
	}
	sp.wanProxy.ModifyResponse = func(resp *http.Response) error {
		resp.Header.Set("X-Route-Mode", "cloudflare-tunnel")
		return nil
	}

	sp.probeOnce()
	go sp.probeLoop()
	return sp
}

func (sp *smartProxy) probeOnce() {
	client := &http.Client{
		Timeout: probeTimeout,
		Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext: (&net.Dialer{
				Timeout: probeTimeout,
			}).DialContext,
		},
	}
	start := time.Now()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, sp.cfg.LANTarget+sp.cfg.ProbePath, nil)
	if err != nil {
		sp.lanHealthy.Store(false)
		return
	}
	resp, err := client.Do(req)
	elapsed := time.Since(start).Milliseconds()
	sp.lastCheck.Store(time.Now().Unix())
	if err != nil {
		fails := sp.lanFailCount.Add(1)
		if fails >= lanFailThreshold {
			if sp.lanHealthy.Swap(false) {
				log.Printf("[%s] 切换模式: LAN -> Cloudflare 隧道 (连续失败 %d 次, 原因: %v)", sp.cfg.Name, fails, err)
			}
			sp.lanRTTMs.Store(-1)
		}
		return
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	ok := resp.StatusCode == http.StatusOK && (sp.cfg.ProbeToken == "" || strings.Contains(string(body), sp.cfg.ProbeToken))
	if ok {
		sp.lanFailCount.Store(0)
		prev := sp.lanHealthy.Swap(true)
		sp.lanRTTMs.Store(elapsed)
		if !prev {
			log.Printf("[%s] 切换模式: Cloudflare 隧道 -> 家庭内网直连 (%s, %dms)", sp.cfg.Name, sp.cfg.LANTarget, elapsed)
		}
	} else {
		fails := sp.lanFailCount.Add(1)
		if fails >= lanFailThreshold {
			prev := sp.lanHealthy.Swap(false)
			sp.lanRTTMs.Store(-1)
			if prev {
				log.Printf("[%s] 切换模式: LAN -> Cloudflare 隧道 (连续 %d 次特征不匹配, status=%d)", sp.cfg.Name, fails, resp.StatusCode)
			}
		}
	}
}

func (sp *smartProxy) probeLoop() {
	ticker := time.NewTicker(probeInterval)
	defer ticker.Stop()
	for range ticker.C {
		sp.probeOnce()
	}
}

func (sp *smartProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if sp.dashboard != nil && sp.dashboard.handle(w, r) {
		return
	}
	if r.URL.Path == "/_router/status" {
		mode := "cloudflare-tunnel"
		if sp.lanHealthy.Load() {
			mode = "lan-direct"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"service":        sp.cfg.Name,
			"mode":           mode,
			"lan_target":     sp.cfg.LANTarget,
			"wan_target":     sp.cfg.WANTarget,
			"lan_rtt_ms":     sp.lanRTTMs.Load(),
			"last_checked_s": time.Now().Unix() - sp.lastCheck.Load(),
		})
		return
	}

	if !sp.lanHealthy.Load() {
		sp.wanProxy.ServeHTTP(w, r)
		return
	}

	var bufferedBody []byte
	canRetry := false
	if r.Body != nil && r.ContentLength >= 0 && r.ContentLength <= maxRetryBodySize {
		data, err := io.ReadAll(io.LimitReader(r.Body, maxRetryBodySize+1))
		r.Body.Close()
		if err == nil && len(data) <= maxRetryBodySize {
			bufferedBody = data
			canRetry = true
			r.Body = io.NopCloser(bytes.NewReader(bufferedBody))
		}
	}

	if !canRetry {
		sp.lanProxy.ServeHTTP(w, r)
		return
	}

	lanFailed := false
	reqStart := time.Now()
	rp := *sp.lanProxy
	rp.ErrorHandler = func(rw http.ResponseWriter, req *http.Request, err error) {
		if req.Context().Err() != nil {
			return
		}
		if time.Since(reqStart) < 5*time.Second {
			log.Printf("[%s] 内网直连建连失败 (%v)，自动无缝切 Cloudflare 隧道重试", sp.cfg.Name, err)
			lanFailed = true
			return
		}
		log.Printf("[%s] 内网长请求异常 (%v)，返回 502", sp.cfg.Name, err)
		http.Error(rw, "upstream proxy error: "+err.Error(), http.StatusBadGateway)
	}
	rp.ServeHTTP(w, r)

	if lanFailed {
		reqRetry := r.Clone(r.Context())
		reqRetry.Body = io.NopCloser(bytes.NewReader(bufferedBody))
		reqRetry.ContentLength = int64(len(bufferedBody))
		sp.wanProxy.ServeHTTP(w, reqRetry)
	}
}

func main() {
	cfg, err := loadRouterConfig()
	if err != nil {
		log.Fatalf("[smart-ai-router] config error: %v", err)
	}

	var panelSP *smartProxy
	if cfg.Panel.LANTarget != "" && cfg.Panel.WANTarget != "" {
		panelSP = newSmartProxy(routeConfig{
			Name:       "AIPanel",
			LANTarget:  cfg.Panel.LANTarget,
			WANTarget:  cfg.Panel.WANTarget,
			ProbePath:  cfg.Panel.ProbePath,
			ProbeToken: cfg.Panel.ProbeToken,
		})
	}

	proxies := make([]*smartProxy, len(cfg.Routes))
	byName := map[string]*smartProxy{}
	for i, rc := range cfg.Routes {
		proxies[i] = newSmartProxy(rc)
		byName[strings.ToLower(rc.Name)] = proxies[i]
	}

	dp := &dashboardProxy{
		internalSecret: cfg.InternalSecret,
		panelProxy:     panelSP,
		aiProxy:        byName["aistudio2api"],
		agyProxy:       byName["antigravity2api"],
		gptProxy:       byName["gptproxy"],
	}
	for _, p := range proxies {
		p.dashboard = dp
	}

	var wg sync.WaitGroup
	for i, rc := range cfg.Routes {
		sp := proxies[i]
		srv := &http.Server{
			Addr:    rc.ListenAddr,
			Handler: sp,
		}
		wg.Add(1)
		go func(c routeConfig, s *http.Server) {
			defer wg.Done()
			log.Printf("[%s] 智能路由已启动: http://%s (在家→%s | 外出→%s)", c.Name, c.ListenAddr, c.LANTarget, c.WANTarget)
			if err := s.ListenAndServe(); err != nil {
				log.Fatalf("[%s] listen error: %v", c.Name, err)
			}
		}(rc, srv)
	}
	wg.Wait()
}
