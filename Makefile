MODULES := ai-pool ai-panel smart-ai-router
PLATFORMS := linux/amd64 linux/arm64 darwin/arm64 darwin/amd64 windows/amd64
export CGO_ENABLED := 0

.PHONY: build-local build-all vet test clean

build-local:
	@mkdir -p bin
	@for m in $(MODULES); do (cd cmd/$$m && go build -o ../../bin/$$m .) || exit 1; done

build-all:
	@mkdir -p dist
	@for p in $(PLATFORMS); do \
	  os=$${p%/*}; arch=$${p#*/}; \
	  for m in $(MODULES); do \
	    ext=""; flags="-s -w"; \
	    if [ $$os = windows ]; then ext=".exe"; fi; \
	    if [ $$os = windows ] && [ $$m = smart-ai-router ]; then flags="-s -w -H=windowsgui"; fi; \
	    echo "build $$m $$os/$$arch"; \
	    (cd cmd/$$m && GOOS=$$os GOARCH=$$arch go build -ldflags="$$flags" -o ../../dist/$$m-$$os-$$arch$$ext .) || exit 1; \
	  done; \
	done

vet:
	@for m in $(MODULES); do (cd cmd/$$m && go vet ./...) || exit 1; done

test:
	@for m in $(MODULES); do (cd cmd/$$m && go test ./...) || exit 1; done

clean:
	rm -rf dist bin
