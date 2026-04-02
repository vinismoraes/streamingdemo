.PHONY: build test run clean

build:
	go build -o bin/streamingdemo .

test:
	go test ./... -v

run: build
	./bin/streamingdemo

clean:
	rm -rf bin/
