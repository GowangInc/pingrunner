include tools/upstreams.lock
export GOTOOLCHAIN := $(GO_VERSION)
OUT ?= $(CURDIR)/../pingrunner-builds
CACHE ?= $(HOME)/.cache/pingrunner-build
GOFLAGS := -trimpath -buildvcs=false -mod=readonly
export GOFLAGS
APP_OUT ?= $(OUT)/app-v3
export CACHE
.PHONY: check demo demo-linux demo-android demo-mac-inputs interface linux android mac-inputs app-check inspect latency source verify parity mobile lab
check:
	go mod verify
	go test -count=1 ./policy ./desktop ./cmd/demo ./cmd/latency ./updates
	go vet ./policy ./desktop ./cmd/inspect ./cmd/demo ./cmd/latency ./checks ./updates
	python3 -B checks/public_test.py
	python3 -B tools/check-public.py source

demo:
	@mkdir -p "$(CACHE)" "$(OUT)"
	GOOS=js GOARCH=wasm go build -ldflags='-s -w -buildid=' -o "$(CACHE)/planner.wasm" ./cmd/demo
	python3 -B tools/bundle.py "$(CACHE)/planner.wasm" "$$(go env GOROOT)/lib/wasm/wasm_exec.js" "$(OUT)/Pingrunner-v1.html"

interface:
	@mkdir -p "$(CACHE)" "$(APP_OUT)"
	python3 -B tools/bundle.py "$(CACHE)/Pingrunner.html"

linux: interface
	tools/build-engines.sh "$(CACHE)" linux
	python3 -B tools/package.py app-linux "$(APP_OUT)"

android: interface
	tools/build-engines.sh "$(CACHE)" app
	tools/build-android.sh app "$(APP_OUT)"

mac-inputs: interface
	@mkdir -p "$(CACHE)/mac-app"
	cp desktop/macos/Live.swift "$(CACHE)/mac-app/App.swift"
	cp desktop/macos/Live.plist "$(CACHE)/mac-app/Info.plist"
	cp ui/icon.png tools/build-mac.sh LICENSE THIRD_PARTY_NOTICES.md "$(CACHE)/Pingrunner.html" "$(CACHE)/mac-app/"
	tools/build-engines.sh "$(CACHE)" mac

app-check:
	@mkdir -p "$(CACHE)"
	tools/build-engines.sh "$(CACHE)" check

demo-linux: demo
	python3 -B tools/package.py linux "$(OUT)"

demo-android: demo
	tools/build-android.sh demo "$(OUT)"

demo-mac-inputs: demo
	@mkdir -p "$(CACHE)/mac-inputs"
	cp desktop/macos/App.swift desktop/macos/Info.plist ui/icon.png tools/build-mac.sh THIRD_PARTY_NOTICES.md "$(CACHE)/mac-inputs/"
	cp "$(OUT)/Pingrunner-v1.html" "$(CACHE)/mac-inputs/Pingrunner.html"

inspect:
	@mkdir -p "$(CACHE)"
	go build -o "$(CACHE)/inspect" ./cmd/inspect

latency:
	@mkdir -p "$(CACHE)"
	go build -o "$(CACHE)/latency" ./cmd/latency

MIHOMO ?= /usr/bin/verge-mihomo
SING_BOX ?= $(CACHE)/sing-box-$(SING_BOX_VERSION)-linux-amd64/sing-box
parity:
	@mkdir -p "$(CACHE)"
	@printf '%s  %s\n' "$(MIHOMO_LINUX_AMD64_SHA256)" "$(MIHOMO)" "$(SING_BOX_LINUX_AMD64_SHA256)" "$(SING_BOX)" | sha256sum -c -
	go test -tags=integration -c -o "$(CACHE)/parity" ./checks
	unshare -Urn -- sh -ec 'ip link set lo up; exec "$$@"' sh "$(CACHE)/parity" -test.v -test.timeout=60s -mihomo "$(MIHOMO)" -box "$(SING_BOX)"

mobile:
	tools/build-engines.sh "$(CACHE)"

lab:
	@mkdir -p -m 700 "$(CACHE)/private"
	tools/build-android.sh lab "$(CACHE)/private"

source:
	python3 -B tools/package.py source "$(APP_OUT)"

verify:
	python3 -B tools/package.py verify "$(APP_OUT)"
