# Developer shortcuts. `make check` is what must pass before a change is done.

.PHONY: build check format test update-golden packages

build:
	go build -o bin/aibox ./cmd/aibox

# Fails when a file is not gofmt-formatted, then runs vet and all tests.
check:
	@unformatted="$$(gofmt -l .)"; \
	if [ -n "$$unformatted" ]; then \
		echo "These files need 'make format':"; echo "$$unformatted"; exit 1; \
	fi
	go vet ./...
	go test ./...

format:
	gofmt -w .

test:
	go test ./...

# Rewrites the golden files in testdata/ from the current output. Review the diff afterwards.
# Only these packages have golden files and know the -update flag.
update-golden:
	go test ./internal/containerfile/ ./internal/container/ -update

# Builds the RPM, the .deb and the archive of a release into dist/ and publishes
# nothing. Needs GoReleaser (https://goreleaser.com/install/).
packages:
	goreleaser release --snapshot --clean
