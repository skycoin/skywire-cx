.PHONY: check check-noise-vectors test-noise-vectors test-noise-interop vet-noise-oracle check-dmsg-vectors test-dmsg-objects vet-dmsg-oracle test-disc-vectors test-disc-interop test-yamux-vectors test-session-interop help

# CX is the cx binary, built from skycoin-cx at or after skycoin-cx#643.
CX ?= cx
NOISE := dmsg-cx/noise
NOISE_CX := $(NOISE)/noise.cx $(NOISE)/noise-kk.cx $(NOISE)/noise-transport.cx $(NOISE)/tests/noise-vectors.cx
DMSG := dmsg-cx/dmsg
DMSG_CX := dmsg-cx/gob/gob-encoder.cx dmsg-cx/gob/gob-decoder.cx $(DMSG)/objects.cx $(DMSG)/request.cx $(DMSG)/response.cx
DISC_CX := dmsg-cx/json/json.cx dmsg-cx/http/http.cx

check: vet-noise-oracle check-noise-vectors test-noise-vectors test-noise-interop vet-dmsg-oracle check-dmsg-vectors test-dmsg-objects test-disc-vectors test-disc-interop test-yamux-vectors test-session-interop ## Every check and test

vet-noise-oracle: ## Vet the Go oracle of dmsg-cx/noise
	cd $(NOISE)/oracle && GOWORK=off go vet .

check-noise-vectors: ## Check that the committed vectors are what skywire's Go code makes now
	cd $(NOISE)/oracle && GOWORK=off go run . vectors -cx ../tests/noise-vectors.cx > ../tests/noise-vectors.txt
	git diff --exit-code -- $(NOISE)/tests/noise-vectors.cx $(NOISE)/tests/noise-vectors.txt

test-noise-vectors: ## CX makes the handshake messages, keys and frames of the Go vectors
	$(CX) --enable=cipher $(NOISE_CX) $(NOISE)/tests/test-noise-vectors.cx
	$(CX) --enable=cipher $(NOISE_CX) $(NOISE)/tests/test-noise-kk.cx

test-noise-interop: ## A CX noise peer against a Go one over TCP on localhost, both ways
	CX=$(CX) $(NOISE)/tests/interop.sh

vet-dmsg-oracle: ## Vet the Go oracle of dmsg-cx/dmsg
	cd $(DMSG)/oracle && GOWORK=off go vet .

check-dmsg-vectors: ## Check that the committed dmsg vectors are what skywire's Go code makes now
	cd $(DMSG)/oracle && GOWORK=off go run . vectors -keep ../tests/dmsg-vectors.txt -cx ../tests/dmsg-vectors.cx > ../tests/dmsg-vectors.txt.new
	mv $(DMSG)/tests/dmsg-vectors.txt.new $(DMSG)/tests/dmsg-vectors.txt
	git diff --exit-code -- $(DMSG)/tests/dmsg-vectors.cx $(DMSG)/tests/dmsg-vectors.txt

test-dmsg-objects: ## CX encodes, decodes and signs the signed objects as Go, and Go verifies the CX ones
	$(CX) --enable=cipher $(DMSG_CX) $(DMSG)/tests/dmsg-vectors.cx $(DMSG)/tests/test-dmsg-objects.cx > $(DMSG)/tests/objects.log
	grep -v '^signed ' $(DMSG)/tests/objects.log
	cd $(DMSG)/oracle && GOWORK=off go run . verify < ../tests/objects.log
	rm $(DMSG)/tests/objects.log

test-disc-vectors: ## CX reads the HTTP responses and JSON of Go's net/http and encoding/json
	$(CX) $(DISC_CX) $(DMSG)/tests/dmsg-vectors.cx dmsg-cx/disc/tests/test-disc-vectors.cx

test-disc-interop: ## The CX discovery client looks entries up in skywire's Go dmsg discovery on localhost
	CX=$(CX) dmsg-cx/disc/tests/interop.sh

test-yamux-vectors: ## CX writes and reads the bytes of dmsg's Go yamux client and server
	$(CX) dmsg-cx/yamux/yamux.cx $(DMSG)/tests/dmsg-vectors.cx dmsg-cx/yamux/tests/test-yamux-vectors.cx

test-session-interop: ## A CX dmsg client finds a Go client in discovery and talks to it through a Go dmsg server
	CX=$(CX) $(DMSG)/tests/session.sh

help: ## Show the targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | sed 's/:.*## /\t/'
