# make deploy で、テスト・ビルド・再起動までを行う
.PHONY: build test deploy install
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
