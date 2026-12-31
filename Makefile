.PHONY: all test clean
export CGO_ENABLED=0
all:
	mkdir -p bin
	go build -o bin/csm ./cmd/csm
	go build -ldflags '-X main.version=v1' -o bin/driver-v1 ./cmd/block-driver
	go build -ldflags '-X main.version=v2' -o bin/driver-v2 ./cmd/block-driver
	go build -ldflags '-X main.version=v1' -o bin/sequence-v1 ./cmd/sequence
	go build -ldflags '-X main.version=v2' -o bin/sequence-v2 ./cmd/sequence

test: all
	go test -count=1 -v ./...

clean:
	rm -rf bin

.PHONY: integration-test handoff
integration-test:
	cd integration && go test -count=1 ./... && go vet ./...

handoff: integration-test
	cd integration && python3 -u handoff.py
	cd integration && python3 -u handoff.py --yield-first

.PHONY: kernel-switch
kernel-switch: integration-test
	cd integration && python3 -u kernel.py
	cd integration && python3 -u kernel.py --rolling --cores 2

.PHONY: native-switch
native-switch: integration-test
	cd integration && python3 -u kernel.py --native
	cd integration && env KERNEL="$$KERNEL_NEXT" KERNEL_NEXT="$$KERNEL" python3 -u kernel.py --native --cores 2

.PHONY: cross-kernel
cross-kernel: integration-test
	cd integration && python3 -u cross.py

.PHONY: continuation
continuation: integration-test
	cd integration && python3 -u cross.py --native
