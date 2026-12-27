.PHONY: check check-noise-vectors test-noise-vectors test-noise-interop vet-noise-oracle check-dmsg-vectors test-dmsg-objects vet-dmsg-oracle test-disc-vectors test-disc-interop test-yamux-vectors test-session-interop demo-public demo-public-discovery vet-skychat-oracle test-skychat-interop demo-skychat-public chat help

# CX is the cx binary, built from skycoin-cx at or after skycoin-cx#686.
CX ?= cx
NOISE := dmsg-cx/noise
NOISE_CX := $(NOISE)/noise.cx $(NOISE)/noise-kk.cx $(NOISE)/noise-transport.cx $(NOISE)/tests/noise-vectors.cx
DMSG := dmsg-cx/dmsg
DMSG_CX := dmsg-cx/gob/gob-encoder.cx dmsg-cx/gob/gob-decoder.cx $(DMSG)/objects.cx $(DMSG)/request.cx $(DMSG)/response.cx
DISC_CX := dmsg-cx/json/json.cx dmsg-cx/http/http.cx

check: vet-noise-oracle check-noise-vectors test-noise-vectors test-noise-interop vet-dmsg-oracle check-dmsg-vectors test-dmsg-objects test-disc-vectors test-disc-interop test-yamux-vectors test-session-interop vet-skychat-oracle test-skychat-interop ## Every check and test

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

# DMSG_ALL_CX is every package a dmsg client program needs, in compile order.
DMSG_ALL_CX := $(NOISE)/noise.cx $(NOISE)/noise-kk.cx $(NOISE)/noise-transport.cx dmsg-cx/gob/gob-encoder.cx dmsg-cx/gob/gob-decoder.cx dmsg-cx/yamux/yamux.cx $(DISC_CX) dmsg-cx/disc/disc.cx $(DMSG)/objects.cx $(DMSG)/request.cx $(DMSG)/response.cx $(DMSG)/session.cx $(DMSG)/stream.cx $(DMSG)/stream-accept.cx
PUBLIC_SERVER_PK ?= 0255117bf8d4687dacd5f7ac4c241f008060f1972911552a5b67b76f0e7922f5c7
PUBLIC_SERVER_HOST ?= 172.105.179.5
PUBLIC_SERVER_PORT ?= 30085
PUBLIC_DISCOVERY_PK := 022e607e0914d6e7ccda7587f95790c09e126bbd506cc476a1eda852325aadd1aa

demo-public: ## Milestone 1: a CX client talks to a Go client through a public dmsg server (needs the internet)
	CX=$(CX) SERVER_ARGS="-server-pk $(PUBLIC_SERVER_PK) -server-address $(PUBLIC_SERVER_HOST):$(PUBLIC_SERVER_PORT)" $(DMSG)/tests/session.sh public

demo-public-discovery: ## A CX client lists the servers of the public dmsg discovery over dmsg, read only (needs the internet)
	$(CX) --enable=cipher,net,clock $(DMSG_ALL_CX) $(DMSG)/tests/session-http.cx ++$(PUBLIC_SERVER_PK) ++$(PUBLIC_SERVER_HOST) ++$(PUBLIC_SERVER_PORT) ++$(PUBLIC_DISCOVERY_PK) ++80 ++/dmsg-discovery/available_servers

# SKYCHAT_CX is the Skychat client without its terminal, in compile order.
SKYCHAT_CX := $(DMSG_ALL_CX) dmsg-cx/disc/entry-sign.cx $(wildcard dmsg-cx/link/*.cx) $(wildcard dmsg-cx/registration/*.cx) $(wildcard cx-skychat/skychatmessage/*.cx) $(wildcard cx-skychat/skychatdirect/*.cx)
SKYCHAT_KEY_FILE ?= skychat-key.txt

vet-skychat-oracle: ## Vet the Go peers of the Skychat test
	cd cx-skychat/oracle && GOWORK=off go vet .

test-skychat-interop: ## The CX Skychat client and the Go code of a visor exchange messages through a local dmsg server
	CX=$(CX) cx-skychat/tests/skychat.sh local $(SKYCHAT_CX)

demo-skychat-public: ## The same through a public dmsg server and the public discovery (needs the internet)
	CX=$(CX) cx-skychat/tests/skychat.sh public $(SKYCHAT_CX)

chat: ## Chat in the terminal over a public dmsg server, the key is in SKYCHAT_KEY_FILE
	umask 077 && $(CX) --enable=cipher,net,clock,file,terminal $(SKYCHAT_CX) $(wildcard cx-skychat/skychatterminal/*.cx) ++$(SKYCHAT_KEY_FILE) ++$(PUBLIC_SERVER_PK) ++$(PUBLIC_SERVER_HOST) ++$(PUBLIC_SERVER_PORT) ++$(PUBLIC_DISCOVERY_PK)

help: ## Show the targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | sed 's/:.*## /\t/'
