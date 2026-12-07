.PHONY: test build build-web build-mac build-windows

test:
	cd agent && go test ./...
	cd relay && go test ./...
	cd web && npm test

build-web:
	cd web && npm run build
	rm -rf agent/cmd/beamdesk/webdist
	cp -R web/dist agent/cmd/beamdesk/webdist

build-mac: build-web
	cd agent && go build -o bin/beamdesk ./cmd/beamdesk

build-windows: build-web
	cd agent && GOOS=windows GOARCH=amd64 go build -o bin/beamdesk.exe ./cmd/beamdesk

build: build-mac build-windows
