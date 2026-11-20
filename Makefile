BIN := bin/fanout

.PHONY: build test vet fmt clean

build:
	go build -o $(BIN) ./cmd/fanout

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -l -w .

clean:
	rm -rf bin dist
