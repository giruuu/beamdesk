.PHONY: test build build-web build-mac build-windows build-relay package clean

test:
	cd agent && go test ./...
	cd relay && go test ./...
	cd web && (test -d node_modules || npm ci) && npm test

build-web:
	cd web && (test -d node_modules || npm ci) && npm run build
	rm -rf agent/cmd/beamdesk/webdist
	cp -R web/dist agent/cmd/beamdesk/webdist

build-mac: build-web
	cd agent && CGO_ENABLED=1 go build -ldflags "-s -w" -o bin/beamdesk ./cmd/beamdesk

build-windows: build-web
	cd agent && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags "-s -w" -o bin/beamdesk.exe ./cmd/beamdesk

build-relay:
	cd relay && go build -ldflags "-s -w" -o bin/beamdesk-relay .

build: build-mac build-windows

package:
	./scripts/package.sh

clean:
	rm -rf agent/bin relay/bin dist
