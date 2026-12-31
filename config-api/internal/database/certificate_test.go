package database_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/changes"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/database"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

// authority signs the certificates of one test.
type authority struct {
	certificate *x509.Certificate
	key         *ecdsa.PrivateKey
	folder      string
}

func newAuthority(t *testing.T) *authority {
	t.Helper()
	a := &authority{folder: t.TempDir()}
	a.certificate = &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"}, IsCA: true, BasicConstraintsValid: true}
	a.write(t, "ca", a.certificate)
	content, err := os.ReadFile(filepath.Join(a.folder, "ca.crt"))
	expect.NoError(t, err)
	block, _ := pem.Decode(content)
	a.certificate, err = x509.ParseCertificate(block.Bytes)
	expect.NoError(t, err)
	return a
}

// write makes a new key and the files name.crt and name.key. The first call makes the authority itself.
func (a *authority) write(t *testing.T, name string, certificate *x509.Certificate) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	expect.NoError(t, err)
	if a.key == nil {
		a.key = key
	}
	certificate.NotBefore, certificate.NotAfter = time.Now().Add(-time.Minute), time.Now().Add(time.Hour)
	signed, err := x509.CreateCertificate(rand.Reader, certificate, a.certificate, key.Public(), a.key)
	expect.NoError(t, err)
	private, err := x509.MarshalPKCS8PrivateKey(key)
	expect.NoError(t, err)
	expect.NoError(t, os.WriteFile(filepath.Join(a.folder, name+".crt"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: signed}), 0o600))
	expect.NoError(t, os.WriteFile(filepath.Join(a.folder, name+".key"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}), 0o600))
}

func (a *authority) writeClient(t *testing.T, serial int64) {
	t.Helper()
	a.write(t, "client", &x509.Certificate{SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: "config-read"}})
}

// startServer speaks only the start of the PostgreSQL protocol. It gives the serial number of each client certificate, or 0.
func (a *authority) startServer(t *testing.T) (port string, serials <-chan int64) {
	t.Helper()
	a.write(t, "server", &x509.Certificate{SerialNumber: big.NewInt(2), IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}})
	pair, err := tls.LoadX509KeyPair(filepath.Join(a.folder, "server.crt"), filepath.Join(a.folder, "server.key"))
	expect.NoError(t, err)
	clients := x509.NewCertPool()
	clients.AddCert(a.certificate)
	config := &tls.Config{Certificates: []tls.Certificate{pair}, ClientCAs: clients, ClientAuth: tls.VerifyClientCertIfGiven, MinVersion: tls.VersionTLS13}
	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	expect.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	seen := make(chan int64, 100)
	go func() {
		for {
			connection, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			seen <- clientSerial(t.Context(), connection, config)
			_ = connection.Close()
		}
	}()
	_, port, err = net.SplitHostPort(listener.Addr().String())
	expect.NoError(t, err)
	return port, seen
}

func clientSerial(ctx context.Context, connection net.Conn, config *tls.Config) int64 {
	// The client asks for TLS with 8 bytes, and the server says yes with "S".
	if _, err := io.ReadFull(connection, make([]byte, 8)); err != nil {
		return -1
	}
	if _, err := connection.Write([]byte("S")); err != nil {
		return -1
	}
	secured := tls.Server(connection, config)
	if err := secured.HandshakeContext(ctx); err != nil {
		return -1
	}
	if certificates := secured.ConnectionState().PeerCertificates; len(certificates) > 0 {
		return certificates[0].SerialNumber.Int64()
	}
	return 0
}

func TestEachConnectionUsesTheNewestCertificate(t *testing.T) {
	t.Parallel()
	a := newAuthority(t)
	port, serials := a.startServer(t)
	a.writeClient(t, 10)
	file := func(name string) string { return filepath.Join(a.folder, name) }
	opened, err := database.Open(t.Context(), "host=127.0.0.1 port="+port+" user=config-read dbname=settings sslmode=verify-full sslrootcert="+
		file("ca.crt")+" sslcert="+file("client.crt")+" sslkey="+file("client.key"))
	expect.NoError(t, err)
	defer opened.Close()
	reader := expect.Must(changes.NewStore(opened))
	for _, serial := range []int64{10, 11} {
		a.writeClient(t, serial)
		// The server ends each connection after the certificate.
		if _, err := reader.Domains(t.Context()); !database.IsUnavailable(err) {
			t.Errorf("Domains = %v", err)
		}
		expect.Equal(t, "serial number of the client certificate", <-serials, serial)
		for len(serials) > 0 {
			<-serials
		}
	}
}
