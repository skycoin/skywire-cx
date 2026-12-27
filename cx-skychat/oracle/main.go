// Command oracle runs Skychat peers from skywire's own Go code, which the CX
// Skychat client of cx-skychat must talk to. The peers are the direct message
// controller of a visor, pkg/skychat/dm, on a dmsg client of their own.
//
//	oracle local    also runs a dmsg server and a dmsg discovery on localhost
//	oracle public   uses the public dmsg servers and the public discovery
//
// It prints what the CX client needs to know, then what the peers see, until
// its standard input ends. The echo peer sends each text back. On the text
// "call back" the caller peer, which the CX client never dialed, sends a
// message to the CX client.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/skycoin/skywire/deployment"
	"github.com/skycoin/skywire/pkg/app/appnet"
	"github.com/skycoin/skywire/pkg/cipher"
	"github.com/skycoin/skywire/pkg/dmsg/disc"
	"github.com/skycoin/skywire/pkg/dmsg/disc/metrics"
	discoveryapi "github.com/skycoin/skywire/pkg/dmsg/discovery/api"
	"github.com/skycoin/skywire/pkg/dmsg/discovery/store"
	"github.com/skycoin/skywire/pkg/dmsg/dmsg"
	"github.com/skycoin/skywire/pkg/dmsg/dmsgclient"
	"github.com/skycoin/skywire/pkg/logging"
	"github.com/skycoin/skywire/pkg/routing"
	"github.com/skycoin/skywire/pkg/skychat/dm"
)

// receiptTimeout is how long a peer waits for the receipt of the CX client.
const receiptTimeout = 20 * time.Second

func main() {
	mode := ""
	if len(os.Args) == 2 {
		mode = os.Args[1]
	}
	if err := oracleRun(mode); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func oracleRun(mode string) error {
	logging.SetLevel(logging.FatalLevel)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var servers []*disc.Entry
	var discoveryAddress string
	switch mode {
	case "local":
		server, address, err := networkLocalStart(ctx)
		if err != nil {
			return err
		}
		servers, discoveryAddress = []*disc.Entry{server}, address
	case "public":
		for index := range dmsg.Prod.DmsgServers {
			servers = append(servers, &dmsg.Prod.DmsgServers[index])
		}
		discoveryAddress = deployment.Prod.DmsgDiscoveryDmsg
	default:
		return errors.New("usage: oracle local|public")
	}

	caller, _, callerPK, err := peerStart(ctx, servers, discoveryAddress, nil)
	if err != nil {
		return err
	}
	var echo *dm.Controller
	var echoClient *dmsg.Client
	echo, echoClient, echoPK, err := peerStart(ctx, servers, discoveryAddress, func(event dm.Event) {
		if event.Dir != "in" {
			return
		}
		fmt.Printf("go received %q from %s\n", event.Text, event.Peer)
		// A send waits for its receipt, which the caller of this function reads.
		go func() {
			messageSend(ctx, "echo", echo, event.Peer, event.Text)
			if event.Text == "call back" {
				fmt.Printf("go echo is now on the servers %s\n", strings.Join(echoClient.ConnectedServersPK(), " "))
				messageSend(ctx, "caller", caller, event.Peer, "hello from a peer you never dialed")
			}
		}()
	})
	if err != nil {
		return err
	}
	server := serverApart(servers, echoClient.ConnectedServersPK())
	host, port, err := net.SplitHostPort(server.Server.Address)
	if err != nil {
		return err
	}
	fmt.Printf("server %s\nhost %s\nport %s\nwebsocket %s\n", server.Static.Hex(), host, port, server.Server.AddressWS)
	fmt.Printf("go echo is on the servers %s\n", strings.Join(echoClient.ConnectedServersPK(), " "))
	fmt.Printf("discovery %s\n", dmsg.ExtractPKFromDmsgAddr(discoveryAddress))
	fmt.Printf("caller %s\necho %s\nready\n", callerPK.Hex(), echoPK.Hex())
	_, err = io.Copy(io.Discard, os.Stdin)
	return err
}

func messageSend(ctx context.Context, name string, from *dm.Controller, to, text string) {
	var pk cipher.PubKey
	if err := pk.Set(to); err != nil {
		fmt.Printf("go %s: %v\n", name, err)
		return
	}
	result, err := from.Send(ctx, pk, appnet.TypeDmsg, text, dm.SendOpts{WaitAck: receiptTimeout})
	fmt.Printf("go %s sent %q receipt %v error %v\n", name, text, result.Acked, err)
}

// peerStart starts a Skychat peer with a new random key that registers in the
// discovery.
func peerStart(ctx context.Context, servers []*disc.Entry, discoveryAddress string, onEvent func(dm.Event)) (*dm.Controller, *dmsg.Client, cipher.PubKey, error) {
	pk, sk := cipher.GenerateKeyPair()
	log := logging.MustGetLogger("peer")
	client, _, err := dmsgclient.StartDmsgSeeded(ctx, log, pk, sk, servers, discoveryAddress, false)
	if err != nil {
		return nil, nil, pk, err
	}
	controller := dm.New(dm.Config{
		Client:   dmsgNetwork{client},
		Networks: []appnet.Type{appnet.TypeDmsg},
		OnEvent:  onEvent,
	})
	return controller, client, pk, controller.Start(ctx)
}

// dmsgNetwork gives the controller a dmsg client in place of a visor.
type dmsgNetwork struct{ client *dmsg.Client }

func (n dmsgNetwork) Dial(address appnet.Addr) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := n.client.Dial(ctx, dmsg.Addr{PK: address.PubKey, Port: uint16(address.Port)})
	if err != nil {
		return nil, err
	}
	return appnet.WrapConn(conn)
}

func (n dmsgNetwork) Listen(_ appnet.Type, port routing.Port) (net.Listener, error) {
	listener, err := n.client.Listen(uint16(port))
	if err != nil {
		return nil, err
	}
	return dmsgNetworkListener{listener}, nil
}

type dmsgNetworkListener struct{ net.Listener }

func (l dmsgNetworkListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return appnet.WrapConn(conn)
}

// networkLocalStart runs a dmsg server and a dmsg discovery that clients
// reach over dmsg, as the public one. It returns the entry of the server and
// the dmsg address of the discovery.
func networkLocalStart(ctx context.Context) (*disc.Entry, string, error) {
	log := logging.MustGetLogger("network")
	api := discoveryapi.New(log, store.NewMock(), metrics.NewEmpty(), true, false, false, "", "", 0)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "", err
	}
	go http.Serve(listener, api) //nolint:errcheck,gosec
	discovery := func() disc.APIClient {
		return disc.NewHTTP("http://"+listener.Addr().String(), &http.Client{Timeout: 10 * time.Second}, log)
	}

	serverPK, serverSK := cipher.GenerateKeyPair()
	server := dmsg.NewServer(serverPK, serverSK, discovery(), &dmsg.ServerConfig{MaxSessions: 16, UpdateInterval: dmsg.DefaultUpdateInterval}, nil)
	serverListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "", err
	}
	go server.Serve(serverListener, serverListener.Addr().String()) //nolint:errcheck
	webSocketListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "", err
	}
	webSocketAddress := "ws://" + webSocketListener.Addr().String() + "/dmsg"
	go server.ServeWS(webSocketListener, webSocketAddress) //nolint:errcheck
	<-server.Ready()

	discoveryPK, discoverySK := cipher.GenerateKeyPair()
	client := dmsg.NewClient(discoveryPK, discoverySK, discovery(), dmsg.DefaultConfig())
	go client.Serve(ctx)
	<-client.Ready()
	discoveryListener, err := client.Listen(80)
	if err != nil {
		return nil, "", err
	}
	go http.Serve(discoveryListener, api) //nolint:errcheck,gosec
	address := serverListener.Addr().String()
	entry := disc.NewServerEntry(serverPK, 1, address, 16)
	entry.Server.AddressWS = webSocketAddress
	return entry, "dmsg://" + discoveryPK.Hex() + ":80", nil
}

// serverApart returns a server the peer is not on, so the messages also cross
// the link between two dmsg servers, or the first one when there is no other.
func serverApart(servers []*disc.Entry, peerServers []string) *disc.Entry {
	for _, server := range servers {
		if !slices.Contains(peerServers, server.Static.Hex()) {
			return server
		}
	}
	return servers[0]
}
