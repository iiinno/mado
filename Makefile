# make deploy で、テスト・ビルド・再起動までを行う。make apk は Android アプリを dist/mado.apk に作る
.PHONY: build test deploy install apk release

# 版は、いちばん新しい v0.1.0 のようなタグから決める。タグの後のコミットは、0.1.0+3 のように数を付ける
TAG := $(shell git describe --tags --long --match 'v*' 2>/dev/null || echo v0.0.1-0-x)
NAME := $(shell echo $(TAG) | awk -F'[v.-]' '{print $$2 "." $$3 "." $$4 ($$5 ? "+" $$5 : "")}')
CODE := $(shell echo $(TAG) | awk -F'[v.-]' '{print (($$2 * 100 + $$3) * 100 + $$4) * 1000 + $$5}')
GO := CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(NAME)"

build:
	$(GO) -o bin/mado .
test:
	go vet . && go test .
deploy: test build
	systemctl --user restart mado
install: build
	@bin/mado setup

export JAVA_HOME ?= $(HOME)/.local/opt/jdk-21
export ANDROID_HOME ?= $(HOME)/.local/opt/android-sdk
export ANDROID_NDK_HOME ?= $(lastword $(wildcard $(ANDROID_HOME)/ndk/*))
TOOLS := $(CURDIR)/bin/tools
AAR := android/app/libs/core.aar
ABI ?= android/arm64

# アプリの中でTailscaleにつなぐ部分。使わない機能を外して小さくする
# gomobile はソースの場所を部品に書き込む。配布物に作った人のフォルダ名を残さないように、決まった場所へ写して作る
CORE := /tmp/mado-core
$(AAR): $(wildcard android/core/*.go) android/core/go.mod
	mkdir -p $(TOOLS) android/app/libs
	mkdir -p $(CORE) && cp android/core/* $(CORE)/
	cd $(CORE) && GOBIN=$(TOOLS) go install tool
	cd $(CORE) && PATH=$(TOOLS):$(JAVA_HOME)/bin:$(PATH) gomobile bind -target=$(ABI) -androidapi 30 -javapkg jp.mado \
		-trimpath -ldflags "-s -w" -o $(CURDIR)/$(AAR) \
		-tags "$(shell cd android/core && go run tailscale.com/cmd/featuretags --min --tsnet --add=nattraversal,ipnbus,portmapper,bakedroots)" .

# 署名の鍵。なくすと、入れ直さない限りアプリを更新できない
data/android.jks:
	sh android/key.sh

# 接続先は入れない。PCのmadoが、スマートフォンへ渡すときに書き足す
apk: $(AAR) data/android.jks
	cd android && ./gradlew -q assembleRelease -Pbuild=$(CODE) -Pname=$(NAME)
	mkdir -p dist
	cp android/app/build/outputs/apk/release/app-release.apk dist/mado.apk
	echo $(CODE) > dist/version
	ls -l dist/mado.apk
	@if unzip -p dist/mado.apk | grep -aqF "$(HOME)"; then echo "APKに $(HOME) が残っています"; exit 1; fi

# 配布物。展開したフォルダの bin/mado setup だけで使えるように、アプリも一緒に入れる
release: test apk
	for arch in amd64 arm64; do \
		out=dist/release/$$arch/mado; mkdir -p $$out/bin $$out/dist && \
		GOOS=linux GOARCH=$$arch $(GO) -o $$out/bin/mado . && \
		cp dist/mado.apk dist/version $$out/dist/ && cp LICENSE THIRD_PARTY.md README.md README.en.md $$out/ && \
		tar -C dist/release/$$arch --owner=0 --group=0 -czf dist/release/mado-linux-$$arch.tar.gz mado || exit 1; \
	done
	cd dist/release && sha256sum mado-linux-*.tar.gz > SHA256SUMS && cat SHA256SUMS
