# make deploy で、テスト・ビルド・再起動までを行う。make apk は Android アプリを dist/mado.apk に作る
.PHONY: build test deploy install apk release packages publish

# 版は、いちばん新しい v0.1.0 のようなタグから決める。タグの後のコミットは、0.1.0+3 のように数を付ける
TAG := $(shell git describe --tags --long --match 'v*' 2>/dev/null || echo v0.0.1-0-x)
NAME := $(shell echo $(TAG) | awk -F'[v.-]' '{print $$2 "." $$3 "." $$4 ($$5 ? "+" $$5 : "")}')
CODE := $(shell echo $(TAG) | awk -F'[v.-]' '{print (($$2 * 100 + $$3) * 100 + $$4) * 1000 + $$5}')
GO := CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(NAME)"

build:
	$(GO) -o bin/mado .
test:
	go vet . && go test .
	GOOS=darwin go vet . && GOOS=windows go vet . ./launcher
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
release: test apk packages
TARGETS ?= linux-amd64 linux-arm64 darwin-amd64 darwin-arm64 windows-amd64 windows-arm64
packages:
	rm -rf dist/release && mkdir -p dist/release
	for t in $(TARGETS); do \
		os=$${t%-*}; export GOOS=$$os GOARCH=$${t#*-}; out=dist/release/$$t/mado; mkdir -p $$out/bin $$out/dist && \
		cp LICENSE THIRD_PARTY.md README.md README.en.md $$out/ && { cp dist/mado.apk dist/version $$out/dist/ 2>/dev/null || test -n "$(NOAPK)"; } && \
		if [ $$os = windows ]; then \
			$(GO) -o $$out/bin/mado.exe . && $(GO) -ldflags "-s -w -H windowsgui" -o $$out/bin/mado-serve.exe ./launcher && \
			(cd dist/release/$$t && python3 -m zipfile -c ../mado-$$t.zip mado); \
		else \
			$(GO) -o $$out/bin/mado . && tar -C dist/release/$$t --owner=0 --group=0 -czf dist/release/mado-$$t.tar.gz mado; \
		fi || exit 1; \
	done
	cd dist/release && sha256sum *.* > ../SHA256SUMS && mv ../SHA256SUMS . && cat SHA256SUMS
# 配布物を GitHub に載せる。NOTES に説明のファイルを渡す
publish:
	gh release create $(shell git describe --tags --exact-match) $(wildcard dist/release/*.gz dist/release/*.zip) dist/release/SHA256SUMS --verify-tag --title $(shell git describe --tags --exact-match) --notes-file $(NOTES)
