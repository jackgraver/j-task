.PHONY: build install test
build:
	go build -o bin/j-task ./cmd/j-task
install:
	go build -o $(HOME)/.local/bin/j-task ./cmd/j-task
	ln -sf j-task $(HOME)/.local/bin/jt
	$(HOME)/.local/bin/j-task completion install
test:
	go test ./...
