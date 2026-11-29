.PHONY: check check-noise-vectors test-noise-vectors test-noise-interop vet-noise-oracle help

# CX is the cx binary, built from skycoin-cx at or after skycoin-cx#643.
CX ?= cx
NOISE := dmsg-cx/noise
NOISE_CX := $(NOISE)/noise.cx $(NOISE)/tests/noise-vectors.cx

check: vet-noise-oracle check-noise-vectors test-noise-vectors test-noise-interop ## Every check and test

vet-noise-oracle: ## Vet the Go oracle of dmsg-cx/noise
	cd $(NOISE)/oracle && GOWORK=off go vet .

check-noise-vectors: ## Check that the committed vectors are what skywire's Go code makes now
	cd $(NOISE)/oracle && GOWORK=off go run . vectors -cx ../tests/noise-vectors.cx > ../tests/noise-vectors.txt
	git diff --exit-code -- $(NOISE)/tests/noise-vectors.cx $(NOISE)/tests/noise-vectors.txt

test-noise-vectors: ## CX makes the handshake messages, keys and frames of the Go vectors
	$(CX) --enable=cipher $(NOISE_CX) $(NOISE)/tests/test-noise-vectors.cx

test-noise-interop: ## A CX noise peer against a Go one over TCP on localhost, both ways
	CX=$(CX) $(NOISE)/tests/interop.sh

help: ## Show the targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | sed 's/:.*## /\t/'
