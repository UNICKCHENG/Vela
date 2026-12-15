APP := build/Vela.app/Contents
MYGO ?= mygo
.PHONY: app dmg exe check check-macos check-scale previews try try-setup windows linux android ios notices
app: NOTICE_TARGET := darwin/$(shell go env GOARCH)
app: notices
	mkdir -p $(APP)/MacOS $(APP)/Resources build/Vela.iconset
	version=$$(sh scripts/version.sh) && \
	    go build -trimpath -ldflags="-s -w -X vela/internal/app.appVersion=$$version" -o $(APP)/MacOS/Vela .
	go run ./cmd/icon build/Vela.iconset
	iconutil -c icns build/Vela.iconset -o $(APP)/Resources/Vela.icns
	cp -R packaging/macos/*.lproj $(APP)/Resources/
	cp build/LICENSE build/NOTICE.txt build/THIRD_PARTY.txt $(APP)/Resources/
	cp packaging/macos/Info.plist $(APP)/Info.plist
	plutil -lint $(APP)/Info.plist
	codesign --force --sign - build/Vela.app
	codesign --verify --strict build/Vela.app

dmg: app
	sh scripts/package-macos.sh

exe: windows
	sh scripts/package-windows.sh

check:
	go test -race -vet=all ./...

check-macos:
	go test -race -vet=all -tags rcloneinterop -count=1 ./...

check-scale:
	VELA_SCALE=1 go test -count=1 -run '^TestEmbeddedScale$$' ./internal/syncer

previews:
	mkdir -p build/previews
	VELA_PREVIEW="$(CURDIR)/build/previews" go test -count=1 ./internal/app

try: app
	open -n build/Vela.app --args --local-test

try-setup: app
	open -n build/Vela.app --args --test-setup

notices:
	mkdir -p build
	go run ./cmd/notices $(NOTICE_TARGET)
	cp LICENSE docs/NOTICE.txt build/

windows: NOTICE_TARGET := windows/amd64 windows/arm64
windows: notices
	version=$$(sh scripts/version.sh) && for arch in amd64 arm64; do \
	    CGO_ENABLED=0 GOOS=windows GOARCH=$$arch go build -trimpath -ldflags="-s -w -H=windowsgui -X vela/internal/app.appVersion=$$version" -o build/windows-$$arch/Vela.exe . || exit 1; \
	done

linux: notices
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o build/vela-linux-amd64 .

android: notices
	$(MYGO) build -platform android/arm64 -debug

ios: notices
	$(MYGO) build -platform ios
