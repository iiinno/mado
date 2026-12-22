# make deploy で、テスト・ビルド・再起動までを行う。make apk は Android アプリを dist/mado.apk に作る
.PHONY: build test deploy install apk
build:
	go build -trimpath -ldflags "-s -w" -o bin/mado .
test:
	go vet . && go test .
deploy: test build
	systemctl --user restart mado
install: test build
	mkdir -p data
	systemctl --user link $(CURDIR)/mado.service
	systemctl --user enable --now mado
	tailscale serve --bg --https=8600 http://127.0.0.1:4600

export JAVA_HOME ?= $(HOME)/.local/opt/jdk-21
export ANDROID_HOME ?= $(HOME)/.local/opt/android-sdk
export ANDROID_NDK_HOME ?= $(lastword $(wildcard $(ANDROID_HOME)/ndk/*))
TOOLS := $(CURDIR)/bin/tools
AAR := android/app/libs/core.aar
ABI ?= android/arm64

# アプリの中でTailscaleにつなぐ部分。使わない機能を外して小さくする
$(AAR): $(wildcard android/core/*.go) android/core/go.mod
	mkdir -p $(TOOLS) android/app/libs
	cd android/core && GOBIN=$(TOOLS) go install tool
	cd android/core && PATH=$(TOOLS):$(JAVA_HOME)/bin:$(PATH) gomobile bind -target=$(ABI) -androidapi 30 -javapkg jp.mado \
		-trimpath -ldflags "-s -w" -o ../app/libs/core.aar \
		-tags "$(shell cd android/core && go run tailscale.com/cmd/featuretags --min --tsnet --add=nattraversal,ipnbus,portmapper,bakedroots)" .

# 署名の鍵。なくすと、入れ直さない限りアプリを更新できない
data/android.jks:
	sh android/key.sh

apk: build $(AAR) data/android.jks
	cd android && ./gradlew -q assembleRelease -Porigin=$(patsubst %/f/tmp,%,$(shell bin/mado link /tmp)) -Pbuild=$(shell git rev-list --count HEAD)
	mkdir -p dist
	cp android/app/build/outputs/apk/release/app-release.apk dist/mado.apk
	ls -l dist/mado.apk
