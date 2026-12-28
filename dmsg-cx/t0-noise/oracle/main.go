// Command oracle runs the dmsg noise layer of skywire's Go code, the oracle
// that dmsg-cx/noise must match byte for byte.
//
//	oracle vectors              prints the handshake and frame test vectors
//	oracle respond -listen ADDR echoes frames as a noise XK responder
//	oracle initiate -dial ADDR  sends frames as a noise XK initiator and checks the echo
package main

import (
	"bytes"
	"crypto/mlkem"
	"crypto/mlkem/mlkemtest"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"reflect"
	"strings"
	"time"
	"unsafe"

	flynnnoise "github.com/flynn/noise"
	skycoincipher "github.com/skycoin/skycoin/src/cipher"
	"github.com/skycoin/skywire/pkg/cipher"
	"github.com/skycoin/skywire/pkg/dmsg/noise"
)

// dmsgKeypairPool is the channel dmsg's noise.Secp256k1.GenerateKeypair takes
// every ephemeral key from. Replacing it is the only way to fix the ephemeral
// keys, as dmsg passes no keypair to flynn/noise.
//
//go:linkname dmsgKeypairPool github.com/skycoin/skywire/pkg/dmsg/noise.keypairPool
var dmsgKeypairPool chan flynnnoise.DHKey

// keyPairOfLabel returns the secp256k1 key pair whose secret key is the
// SHA-256 of label.
func keyPairOfLabel(label string) (cipher.PubKey, cipher.SecKey) {
	sk := cipher.SecKey(sha256.Sum256([]byte(label)))
	pk, err := skycoincipher.PubKeyFromSecKey(skycoincipher.SecKey(sk))
	if err != nil {
		panic(err)
	}
	return cipher.PubKey(pk), sk
}

// bytesOfLabels concatenates the SHA-256 of each label.
func bytesOfLabels(labels ...string) []byte {
	var out []byte
	for _, label := range labels {
		sum := sha256.Sum256([]byte(label))
		out = append(out, sum[:]...)
	}
	return out
}

// vectorKeys are the fixed inputs of the vector handshake.
type vectorKeys struct {
	initiatorStaticPK, responderStaticPK       cipher.PubKey
	initiatorStaticSK, responderStaticSK       cipher.SecKey
	initiatorEphemeralPK, responderEphemeralPK cipher.PubKey
	initiatorEphemeralSK, responderEphemeralSK cipher.SecKey
	mlkemSeed                                  []byte // 64 bytes, the initiator's ML-KEM-768 decapsulation key
	mlkemRandom                                []byte // 32 bytes, the responder's encapsulation randomness
}

func vectorKeysMake() vectorKeys {
	var keys vectorKeys
	keys.initiatorStaticPK, keys.initiatorStaticSK = keyPairOfLabel("skywire-cx dmsg-cx noise initiator static")
	keys.responderStaticPK, keys.responderStaticSK = keyPairOfLabel("skywire-cx dmsg-cx noise responder static")
	keys.initiatorEphemeralPK, keys.initiatorEphemeralSK = keyPairOfLabel("skywire-cx dmsg-cx noise initiator ephemeral")
	keys.responderEphemeralPK, keys.responderEphemeralSK = keyPairOfLabel("skywire-cx dmsg-cx noise responder ephemeral")
	keys.mlkemSeed = bytesOfLabels("skywire-cx dmsg-cx noise mlkem seed d", "skywire-cx dmsg-cx noise mlkem seed z")
	keys.mlkemRandom = bytesOfLabels("skywire-cx dmsg-cx noise mlkem encapsulation random")
	return keys
}

// noiseField returns a settable view of the unexported field name of ns.
func noiseField(ns *noise.Noise, name string) reflect.Value {
	field := reflect.ValueOf(ns).Elem().FieldByName(name)
	if !field.IsValid() {
		panic("dmsg noise.Noise has no field " + name)
	}
	return reflect.NewAt(field.Type(), unsafe.Pointer(field.UnsafeAddr())).Elem()
}

// noiseInitiatorMlkemSet gives the initiator the ML-KEM-768 key of seed in
// place of the random one dmsg would make for handshake message 1.
func noiseInitiatorMlkemSet(ns *noise.Noise, seed []byte) {
	dk, err := mlkem.NewDecapsulationKey768(seed)
	if err != nil {
		panic(err)
	}
	ek := dk.EncapsulationKey().Bytes()
	initiator := reflect.New(noiseField(ns, "pqInit").Type().Elem())
	reflect.NewAt(initiator.Elem().Field(0).Type(), unsafe.Pointer(initiator.Elem().Field(0).UnsafeAddr())).Elem().Set(reflect.ValueOf(dk))
	initiator.Elem().Field(1).Set(reflect.ValueOf(ek))
	noiseField(ns, "pqInit").Set(initiator)
	noiseField(ns, "pqSendData").Set(reflect.ValueOf(ek))
}

// noiseResponderMlkemSet replaces the random ML-KEM-768 encapsulation the
// responder made from message 1 by the one of random.
func noiseResponderMlkemSet(ns *noise.Noise, ek []byte, random []byte) {
	key, err := mlkem.NewEncapsulationKey768(ek)
	if err != nil {
		panic(err)
	}
	shared, ciphertext, err := mlkemtest.Encapsulate768(key, random)
	if err != nil {
		panic(err)
	}
	noiseField(ns, "pqSecret").Set(reflect.ValueOf(shared))
	noiseField(ns, "pqSendData").Set(reflect.ValueOf(ciphertext))
}

// noiseTransportKeys returns the keys of the two transport cipher states.
func noiseTransportKeys(ns *noise.Noise) (enc, dec [32]byte) {
	enc = noiseField(ns, "enc").Interface().(*flynnnoise.CipherState).UnsafeKey()
	dec = noiseField(ns, "dec").Interface().(*flynnnoise.CipherState).UnsafeKey()
	return enc, dec
}

// frameRecorder keeps every Write as one frame.
type frameRecorder struct {
	frames [][]byte
	bytes.Buffer
}

func (r *frameRecorder) Write(p []byte) (int, error) {
	r.frames = append(r.frames, append([]byte(nil), p...))
	return r.Buffer.Write(p)
}

// vectorPrinter prints one vector per line, its name and its bytes in hex,
// and keeps the byte vectors for vectorsCxWrite.
type vectorPrinter struct {
	w     io.Writer
	names *[]string
	hexes *[]string
}

func (p vectorPrinter) bytes(name string, value []byte) {
	fmt.Fprintf(p.w, "%s %s\n", name, hex.EncodeToString(value))
	*p.names = append(*p.names, name)
	*p.hexes = append(*p.hexes, hex.EncodeToString(value))
}

func (p vectorPrinter) text(name, value string) {
	fmt.Fprintf(p.w, "%s %s\n", name, value)
}

// vectorCxName turns initiator_static_sk into InitiatorStaticSK.
func vectorCxName(name string) string {
	var out strings.Builder
	for _, word := range strings.Split(name, "_") {
		switch word {
		case "sk", "pk":
			out.WriteString(strings.ToUpper(word))
		default:
			out.WriteString(strings.ToUpper(word[:1]) + word[1:])
		}
	}
	return out.String()
}

// vectorsCxWrite writes the byte vectors as the CX package noisevectors, one
// function per vector, so a CX test needs no file access.
func vectorsCxWrite(path string, names, hexes []string) error {
	var out strings.Builder
	out.WriteString("// Code generated by dmsg-cx/noise/oracle vectors -cx. DO NOT EDIT.\n\n")
	out.WriteString("// Package noisevectors holds the noise vectors of skywire " + vectorSkywireVersion + ".\n")
	out.WriteString("package noisevectors\n\n")
	out.WriteString("func hexValue(digit ui8) (value ui8) {\n\tif digit >= 97UB {\n\t\tvalue = digit - 87UB\n\t} else {\n\t\tvalue = digit - 48UB\n\t}\n}\n\n")
	out.WriteString("func bytesOfHex(text str) (out []ui8) {\n\tvar digits []ui8 = string.BytesOfString(text)\n\tfor i := 0; i+1 < len(digits); i = i + 2 {\n\t\tout = append(out, hexValue(digits[i])*16UB+hexValue(digits[i+1]))\n\t}\n}\n")
	for i, name := range names {
		fmt.Fprintf(&out, "\nfunc %s() (value []ui8) {\n\tvalue = bytesOfHex(\"%s\")\n}\n", vectorCxName(name), hexes[i])
	}
	text := strings.Replace(out.String(), "package noisevectors\n\n", "package noisevectors\n\nimport \"sys/string\"\n\n", 1)
	return os.WriteFile(path, []byte(text), 0o644)
}

// vectorSkywireVersion is the skywire module version go.mod pins.
const vectorSkywireVersion = "v1.3.115-0.20261129130718-b1c5199388f8"

// payloadOfLength returns length bytes of the sequence 0, 1, ..., 250.
func payloadOfLength(length int) []byte {
	out := make([]byte, length)
	for i := range out {
		out[i] = byte(i % 251)
	}
	return out
}

// vectorPayloadsInitiator and vectorPayloadsResponder are the plaintexts of
// the frame vectors. The 5000 byte payload is longer than one frame holds.
var (
	vectorPayloadsInitiator = [][]byte{[]byte("hello responder"), payloadOfLength(5000)}
	vectorPayloadsResponder = [][]byte{[]byte("hello initiator"), []byte("ok!")}
)

func vectorsRun(w io.Writer, cxPath string) error {
	keys := vectorKeysMake()
	var names, hexes []string
	p := vectorPrinter{w, &names, &hexes}
	p.text("protocol", "Noise_XK_Secp256k1_ChaChaPoly_SHA256")
	p.text("skywire", vectorSkywireVersion)
	p.bytes("initiator_static_sk", keys.initiatorStaticSK[:])
	p.bytes("initiator_static_pk", keys.initiatorStaticPK[:])
	p.bytes("responder_static_sk", keys.responderStaticSK[:])
	p.bytes("responder_static_pk", keys.responderStaticPK[:])
	p.bytes("initiator_ephemeral_sk", keys.initiatorEphemeralSK[:])
	p.bytes("initiator_ephemeral_pk", keys.initiatorEphemeralPK[:])
	p.bytes("responder_ephemeral_sk", keys.responderEphemeralSK[:])
	p.bytes("responder_ephemeral_pk", keys.responderEphemeralPK[:])
	p.bytes("mlkem_seed", keys.mlkemSeed)
	p.bytes("mlkem_random", keys.mlkemRandom)

	initiator, err := noise.New(noise.HandshakeXK, noise.Config{
		LocalPK: keys.initiatorStaticPK, LocalSK: keys.initiatorStaticSK,
		RemotePK: keys.responderStaticPK, Initiator: true,
	})
	if err != nil {
		return err
	}
	responder, err := noise.New(noise.HandshakeXK, noise.Config{
		LocalPK: keys.responderStaticPK, LocalSK: keys.responderStaticSK,
	})
	if err != nil {
		return err
	}

	pool := make(chan flynnnoise.DHKey, 2)
	pool <- flynnnoise.DHKey{Private: keys.initiatorEphemeralSK[:], Public: keys.initiatorEphemeralPK[:]}
	pool <- flynnnoise.DHKey{Private: keys.responderEphemeralSK[:], Public: keys.responderEphemeralPK[:]}
	dmsgKeypairPool = pool

	noiseInitiatorMlkemSet(initiator, keys.mlkemSeed)
	msg1, err := initiator.MakeHandshakeMessage()
	if err != nil {
		return fmt.Errorf("message 1: %w", err)
	}
	if err := responder.ProcessHandshakeMessage(msg1); err != nil {
		return fmt.Errorf("read message 1: %w", err)
	}
	dk, _ := mlkem.NewDecapsulationKey768(keys.mlkemSeed)
	noiseResponderMlkemSet(responder, dk.EncapsulationKey().Bytes(), keys.mlkemRandom)
	mlkemShared, mlkemCiphertext, _ := mlkemtest.Encapsulate768(dk.EncapsulationKey(), keys.mlkemRandom)
	p.bytes("mlkem_encapsulation_key", dk.EncapsulationKey().Bytes())
	p.bytes("mlkem_ciphertext", mlkemCiphertext)
	p.bytes("mlkem_shared_key", mlkemShared)

	msg2, err := responder.MakeHandshakeMessage()
	if err != nil {
		return fmt.Errorf("message 2: %w", err)
	}
	if err := initiator.ProcessHandshakeMessage(msg2); err != nil {
		return fmt.Errorf("read message 2: %w", err)
	}
	msg3, err := initiator.MakeHandshakeMessage()
	if err != nil {
		return fmt.Errorf("message 3: %w", err)
	}
	if err := responder.ProcessHandshakeMessage(msg3); err != nil {
		return fmt.Errorf("read message 3: %w", err)
	}
	if !initiator.HandshakeFinished() || !responder.HandshakeFinished() {
		return errors.New("handshake did not finish")
	}
	if !initiator.PQActive() || !responder.PQActive() {
		return errors.New("handshake finished without the post-quantum hybrid")
	}
	if responder.RemoteStatic() != keys.initiatorStaticPK {
		return errors.New("responder learned the wrong initiator key")
	}

	p.bytes("handshake_message_1", msg1)
	p.bytes("handshake_message_2", msg2)
	p.bytes("handshake_message_3", msg3)
	p.bytes("channel_binding", initiator.ChannelBinding())
	initiatorEnc, initiatorDec := noiseTransportKeys(initiator)
	responderEnc, responderDec := noiseTransportKeys(responder)
	if initiatorEnc != responderDec || initiatorDec != responderEnc {
		return errors.New("transport keys differ between the peers")
	}
	p.bytes("transport_key_initiator_to_responder", initiatorEnc[:])
	p.bytes("transport_key_responder_to_initiator", initiatorDec[:])

	if err := framesRun(p, "initiator", initiator, responder, vectorPayloadsInitiator); err != nil {
		return err
	}
	if err := framesRun(p, "responder", responder, initiator, vectorPayloadsResponder); err != nil {
		return err
	}
	if err := windowRun(p, initiator, responder); err != nil {
		return err
	}
	if err := kkRun(p, keys); err != nil {
		return err
	}
	if cxPath == "" {
		return nil
	}
	return vectorsCxWrite(cxPath, names, hexes)
}

// framesRun writes payloads through the ReadWriter of sender, prints each
// frame and checks that receiver reads the payloads back.
func framesRun(p vectorPrinter, senderName string, sender, receiver *noise.Noise, payloads [][]byte) error {
	recorder := &frameRecorder{}
	writer := noise.NewReadWriter(recorder, sender)
	for i, payload := range payloads {
		if _, err := writer.Write(payload); err != nil {
			return err
		}
		p.bytes(fmt.Sprintf("%s_payload_%d", senderName, i+1), payload)
	}
	for i, frame := range recorder.frames {
		p.bytes(fmt.Sprintf("%s_frame_%d", senderName, i+1), frame)
	}
	reader := noise.NewReadWriter(&recorder.Buffer, receiver)
	want := bytes.Join(payloads, nil)
	got := make([]byte, len(want))
	if _, err := io.ReadFull(reader, got); err != nil {
		return fmt.Errorf("%s frames: %w", senderName, err)
	}
	if !bytes.Equal(got, want) {
		return fmt.Errorf("%s frames decrypt to other bytes", senderName)
	}
	return nil
}

// interopPayloads are the payloads the initiator sends and the responder
// echoes in the interop test.
var interopPayloads = [][]byte{[]byte("hello from the initiator"), payloadOfLength(5000), []byte("bye")}

func respondRun(listen string, count int) error {
	keys := vectorKeysMake()
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	defer ln.Close() //nolint:errcheck
	fmt.Printf("listening %s pk %s\n", ln.Addr(), keys.responderStaticPK)
	for range count {
		conn, err := ln.Accept()
		if err != nil {
			return err
		}
		if err := respondConn(conn, keys); err != nil {
			return err
		}
	}
	return nil
}

func respondConn(conn net.Conn, keys vectorKeys) error {
	defer conn.Close() //nolint:errcheck
	ns, err := noise.New(noise.HandshakeXK, noise.Config{LocalPK: keys.responderStaticPK, LocalSK: keys.responderStaticSK})
	if err != nil {
		return err
	}
	nc, err := noise.WrapConn(conn, ns, 10*time.Second)
	if err != nil {
		return fmt.Errorf("handshake: %w", err)
	}
	fmt.Printf("handshake ok pq %v remote %s\n", ns.PQActive(), ns.RemoteStatic())
	buf := make([]byte, 8192)
	total := 0
	for {
		n, err := nc.Read(buf)
		if n > 0 {
			total += n
			if _, werr := nc.Write(buf[:n]); werr != nil {
				return werr
			}
		}
		if errors.Is(err, io.EOF) {
			fmt.Printf("echoed %d bytes\n", total)
			return nil
		}
		if err != nil {
			fmt.Printf("echoed %d bytes, read ended: %v\n", total, err)
			return nil
		}
	}
}

func initiateRun(dial string) error {
	keys := vectorKeysMake()
	conn, err := net.DialTimeout("tcp", dial, 10*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck
	ns, err := noise.New(noise.HandshakeXK, noise.Config{
		LocalPK: keys.initiatorStaticPK, LocalSK: keys.initiatorStaticSK,
		RemotePK: keys.responderStaticPK, Initiator: true,
	})
	if err != nil {
		return err
	}
	nc, err := noise.WrapConn(conn, ns, 10*time.Second)
	if err != nil {
		return fmt.Errorf("handshake: %w", err)
	}
	fmt.Printf("handshake ok pq %v\n", ns.PQActive())
	if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return err
	}
	for i, payload := range interopPayloads {
		if _, err := nc.Write(payload); err != nil {
			return err
		}
		got := make([]byte, len(payload))
		if _, err := io.ReadFull(nc, got); err != nil {
			return fmt.Errorf("echo %d: %w", i+1, err)
		}
		if !bytes.Equal(got, payload) {
			return fmt.Errorf("echo %d differs", i+1)
		}
		fmt.Printf("echo %d ok %d bytes\n", i+1, len(payload))
	}
	return nil
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: oracle vectors | respond -listen ADDR [-count N] | initiate -dial ADDR")
		os.Exit(2)
	}
	flags := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	listen := flags.String("listen", "127.0.0.1:0", "address the responder listens on")
	count := flags.Int("count", 1, "connections the responder serves before it exits")
	dial := flags.String("dial", "", "address the initiator dials")
	cxPath := flags.String("cx", "", "file the vectors command also writes as the CX package noisevectors")
	flags.Parse(os.Args[2:]) //nolint:errcheck
	var err error
	switch os.Args[1] {
	case "vectors":
		err = vectorsRun(os.Stdout, *cxPath)
	case "respond":
		err = respondRun(*listen, *count)
	case "initiate":
		err = initiateRun(*dial)
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "oracle:", err)
		os.Exit(1)
	}
}

// windowNonces are the nonces of the nonce window vectors, in arrival order:
// out of order, replays, a jump past the window, too old nonces, zero, and
// a forged frame (windowForgedIndex) whose nonce is then replayed.
var windowNonces = []uint64{2, 1, 2, 3, 1030, 7, 6, 7, 5, 1029, 1031, 3000, 1977, 1976, 2500, 3001, 2999, 0, 3002, 3002, 3003}

const windowForgedIndex = 18

// windowRun seals one frame body per nonce as the session's writeObject
// does, and opens them in order with DecryptWithNonceWindow, the way a dmsg
// session reads its signed objects.
func windowRun(p vectorPrinter, sender, receiver *noise.Noise) error {
	window := noise.NewNonceWindow()
	var opened []byte
	for i, nonce := range windowNonces {
		payload := []byte(fmt.Sprintf("window frame %d", i+1))
		body := binary.BigEndian.AppendUint64(nil, nonce)
		body = append(body, sender.SealWithNonce(nonce, payload)...)
		if i == windowForgedIndex {
			body[len(body)-1] ^= 1
		}
		got, err := receiver.DecryptWithNonceWindow(window, body)
		p.bytes(fmt.Sprintf("window_body_%d", i+1), body)
		if err != nil {
			opened = append(opened, 0)
			continue
		}
		if !bytes.Equal(got, payload) {
			return fmt.Errorf("window frame %d decrypts to other bytes", i+1)
		}
		opened = append(opened, 1)
		p.bytes(fmt.Sprintf("window_payload_%d", i+1), got)
	}
	p.bytes("window_opened", opened)
	return nil
}

// kkRun prints the vectors of the KK handshake a dmsg stream runs between
// two clients, with the same fixed keys as the XK vectors.
func kkRun(p vectorPrinter, keys vectorKeys) error {
	initiator, err := noise.New(noise.HandshakeKK, noise.Config{
		LocalPK: keys.initiatorStaticPK, LocalSK: keys.initiatorStaticSK,
		RemotePK: keys.responderStaticPK, Initiator: true,
	})
	if err != nil {
		return err
	}
	responder, err := noise.New(noise.HandshakeKK, noise.Config{
		LocalPK: keys.responderStaticPK, LocalSK: keys.responderStaticSK,
		RemotePK: keys.initiatorStaticPK,
	})
	if err != nil {
		return err
	}
	pool := make(chan flynnnoise.DHKey, 2)
	pool <- flynnnoise.DHKey{Private: keys.initiatorEphemeralSK[:], Public: keys.initiatorEphemeralPK[:]}
	pool <- flynnnoise.DHKey{Private: keys.responderEphemeralSK[:], Public: keys.responderEphemeralPK[:]}
	dmsgKeypairPool = pool

	noiseInitiatorMlkemSet(initiator, keys.mlkemSeed)
	msg1, err := initiator.MakeHandshakeMessage()
	if err != nil {
		return fmt.Errorf("kk message 1: %w", err)
	}
	if err := responder.ProcessHandshakeMessage(msg1); err != nil {
		return fmt.Errorf("kk read message 1: %w", err)
	}
	dk, _ := mlkem.NewDecapsulationKey768(keys.mlkemSeed)
	noiseResponderMlkemSet(responder, dk.EncapsulationKey().Bytes(), keys.mlkemRandom)
	msg2, err := responder.MakeHandshakeMessage()
	if err != nil {
		return fmt.Errorf("kk message 2: %w", err)
	}
	if err := initiator.ProcessHandshakeMessage(msg2); err != nil {
		return fmt.Errorf("kk read message 2: %w", err)
	}
	if !initiator.HandshakeFinished() || !responder.HandshakeFinished() || !initiator.PQActive() || !responder.PQActive() {
		return errors.New("kk handshake did not finish with the hybrid")
	}
	p.bytes("kk_handshake_message_1", msg1)
	p.bytes("kk_handshake_message_2", msg2)
	initiatorEnc, initiatorDec := noiseTransportKeys(initiator)
	responderEnc, responderDec := noiseTransportKeys(responder)
	if initiatorEnc != responderDec || initiatorDec != responderEnc {
		return errors.New("kk transport keys differ between the peers")
	}
	p.bytes("kk_transport_key_initiator_to_responder", initiatorEnc[:])
	p.bytes("kk_transport_key_responder_to_initiator", initiatorDec[:])
	if err := framesRun(p, "kk_initiator", initiator, responder, vectorPayloadsInitiator[:1]); err != nil {
		return err
	}
	return framesRun(p, "kk_responder", responder, initiator, vectorPayloadsResponder[:1])
}
