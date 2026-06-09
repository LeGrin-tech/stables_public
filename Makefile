.PHONY: build test dashboard-install dashboard-build dashboard-test docker-build clean ci

BINARY_NAME=stables
GATEWAY_PKG=./gateway/cmd/gateway

build:
	go build -o bin/$(BINARY_NAME) $(GATEWAY_PKG)

test:
	go test ./... -short -count=1

dashboard-install:
	npm --prefix dashboard ci

dashboard-build:
	npm --prefix dashboard run build

dashboard-test:
	npm --prefix dashboard run test:ui

docker-build:
	docker build -t stables:dev .

ci: test dashboard-install dashboard-build dashboard-test

clean:
	rm -rf bin coverage.out dashboard/dist
