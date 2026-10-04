//go:build integration

package edge_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/md5"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type matrixImage struct{ Name, Image string }
type observation struct {
	Raw, Hash string
	Count     int
}
type probe struct {
	id, httpAddress, tlsAddress, directory string
	pool                                   *x509.CertPool
}

func command(t *testing.T, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	output, err := exec.CommandContext(ctx, args[0], args[1:]...).CombinedOutput()
	require.NoError(t, err, "%s: %s", args[0], output)
	return strings.TrimSpace(string(output))
}

// M0-09 / §15.1：同一 amd64 包在六个原始系统镜像运行，不安装运行时依赖。
// Run the same amd64 archive on six untouched distributions, without installing dependencies.
func TestM009Runtime(t *testing.T) {
	repo, err := filepath.Abs("../../../..")
	require.NoError(t, err)
	output, err := exec.Command("python3", filepath.Join(repo, "edge/build/runtime.py"), "--cached-only").CombinedOutput()
	if err != nil {
		if os.Getenv("CDN_CHECK_FULL") != "1" {
			var code *exec.ExitError
			if errors.As(err, &code) && code.ExitCode() == 3 {
				t.Skip("运行包相关测试：未运行（需 make check-full）；没有有效缓存包")
			}
		}
		t.Fatalf("runtime cache verification: %v: %s", err, output)
	}
	var lock struct {
		RuntimeMatrix []matrixImage `json:"runtime_matrix"`
	}
	require.NoError(t, json.Unmarshal(read(t, filepath.Join(repo, "edge/images.lock.json")), &lock))
	if os.Getenv("CDN_CHECK_FULL") != "1" {
		lock.RuntimeMatrix = lock.RuntimeMatrix[1:2]
	}
	version := strings.TrimSpace(string(read(t, filepath.Join(repo, "edge/VERSION"))))
	archive := filepath.Join(repo, "dist/edge/cdn-openresty-"+version+"-linux-amd64.tar.gz")
	for _, image := range lock.RuntimeMatrix {
		t.Run(image.Name, func(t *testing.T) {
			p := startProbe(t, repo, archive, image.Image)
			command(t, "docker", "exec", p.id, "/runtime/cdn-openresty/bin/openresty", "-v")
			t.Log(command(t, "docker", "exec", p.id, "sh", "-c", "cat /etc/os-release; getconf GNU_LIBC_VERSION; uname -m; /runtime/cdn-openresty/nginx/sbin/nginx -V"))
			command(t, "docker", "exec", p.id, "/runtime/cdn-openresty/nginx/sbin/nginx", "-p", "/probe", "-c", "/probe/nginx.conf", "-t")
			t.Run("FFI_binary_lengths", func(t *testing.T) { p.checkFFI(t, repo) })
			t.Run("TLS12_TLS13_resumption", func(t *testing.T) { p.checkTLS(t) })
			t.Run("JA3_raw_order_GREASE_unknown_fragmentation", func(t *testing.T) { p.checkRawHello(t) })
			oldWorker := p.worker(t)
			command(t, "docker", "exec", p.id, "/runtime/cdn-openresty/nginx/sbin/nginx", "-p", "/probe", "-c", "/probe/nginx.conf", "-s", "reload")
			require.Eventually(t, func() bool { return p.worker(t) != oldWorker }, 10*time.Second, 100*time.Millisecond)
			p.checkFFI(t, repo)
			p.checkTLS(t)
			command(t, "docker", "exec", p.id, "/runtime/cdn-openresty/nginx/sbin/nginx", "-p", "/probe", "-c", "/probe/nginx.conf", "-s", "quit")
			require.Equal(t, "0", command(t, "docker", "wait", p.id))
		})
	}
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	value, err := os.ReadFile(path)
	require.NoError(t, err)
	return value
}

func startProbe(t *testing.T, repo, archive, image string) *probe {
	t.Helper()
	dir := t.TempDir()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "M0-09 ephemeral test"},
		DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	require.NoError(t, err)
	keyDER, err := x509.MarshalECPrivateKey(key)
	require.NoError(t, err)
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	require.NoError(t, os.WriteFile(filepath.Join(dir, "cert.pem"), certPEM, 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "key.pem"), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "nginx.conf"), read(t, filepath.Join(repo, "edge/test/probe.conf")), 0600))
	pool := x509.NewCertPool()
	require.True(t, pool.AppendCertsFromPEM(certPEM))
	id := command(t, "docker", "create", "--platform", "linux/amd64", "-p", "127.0.0.1::8080", "-p", "127.0.0.1::8443",
		"-v", archive+":/package.tar.gz:ro", "-v", dir+":/probe", "-v", filepath.Join(repo, "dist/edge/tools")+":/test-tools:ro", image,
		"sh", "-c", "mkdir /runtime && tar -xzf /package.tar.gz -C /runtime && exec /runtime/cdn-openresty/nginx/sbin/nginx -p /probe -c /probe/nginx.conf -g 'daemon off;'")
	lines := strings.Split(id, "\n")
	id = lines[len(lines)-1]
	t.Cleanup(func() {
		if t.Failed() {
			t.Log(command(t, "docker", "logs", id))
		}
		command(t, "docker", "rm", "-f", id)
	})
	command(t, "docker", "start", id)
	p := &probe{id: id, directory: dir, pool: pool,
		httpAddress: "http://" + command(t, "docker", "port", id, "8080/tcp"), tlsAddress: command(t, "docker", "port", id, "8443/tcp")}
	client := &http.Client{Timeout: time.Second}
	require.Eventually(t, func() bool {
		response, requestErr := client.Get(p.httpAddress + "/ready")
		if requestErr != nil {
			return false
		}
		response.Body.Close()
		return response.StatusCode == http.StatusOK
	}, 30*time.Second, 100*time.Millisecond)
	return p
}

func (p *probe) last(t *testing.T) observation {
	t.Helper()
	client := &http.Client{Timeout: 3 * time.Second}
	response, err := client.Get(p.httpAddress + "/last")
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	var result observation
	require.NoError(t, json.NewDecoder(response.Body).Decode(&result))
	return result
}

func (p *probe) worker(t *testing.T) string {
	t.Helper()
	response, err := (&http.Client{Timeout: 3 * time.Second}).Get(p.httpAddress + "/worker")
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	value, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	return string(value)
}

func (p *probe) checkFFI(t *testing.T, _ string) {
	t.Helper()
	for i, input := range []string{"", "ordinary search", "1 OR 1=1--", "<script>alert(1)</script>", "<img src=x onerror=alert(1)>", "hello\x00' OR 1=1--", "中文 café", "'", strings.Repeat("x", 4096)} {
		require.NoError(t, os.WriteFile(filepath.Join(p.directory, "input.bin"), []byte(input), 0600))
		oracle := command(t, "docker", "exec", p.id, "/test-tools/injection-oracle", "/probe/input.bin")
		var sql, xss int
		_, err := fmt.Sscanf(oracle, "%d %d", &sql, &xss)
		require.NoError(t, err)
		response, err := (&http.Client{Timeout: 3 * time.Second}).Post(p.httpAddress+"/ffi", "application/octet-stream", strings.NewReader(input))
		require.NoError(t, err)
		body, err := io.ReadAll(response.Body)
		response.Body.Close()
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, response.StatusCode, "vector %d: %s", i, body)
		var result struct {
			SQLi bool `json:"sqli"`
			XSS  bool `json:"xss"`
		}
		require.NoError(t, json.Unmarshal(body, &result))
		require.Equal(t, sql == 1, result.SQLi, "vector %d", i)
		require.Equal(t, xss == 1, result.XSS, "vector %d", i)
		if i == 2 {
			require.True(t, result.SQLi, "SQLi positive control")
		}
		if i == 3 || i == 4 {
			require.True(t, result.XSS, "XSS positive control")
		}
	}
}

type recordingConn struct {
	net.Conn
	written bytes.Buffer
}

func (c *recordingConn) Write(data []byte) (int, error) {
	n, err := c.Conn.Write(data)
	c.written.Write(data[:n])
	return n, err
}

func (p *probe) checkTLS(t *testing.T) {
	t.Helper()
	for _, version := range []uint16{tls.VersionTLS12, tls.VersionTLS13} {
		cache := tls.NewLRUClientSessionCache(4)
		for round := range 2 {
			conn, err := net.DialTimeout("tcp", p.tlsAddress, 3*time.Second)
			require.NoError(t, err)
			recorder := &recordingConn{Conn: conn}
			secure := tls.Client(recorder, &tls.Config{RootCAs: p.pool, ServerName: "localhost", MinVersion: version, MaxVersion: version, ClientSessionCache: cache})
			require.NoError(t, secure.SetDeadline(time.Now().Add(5*time.Second)))
			require.NoError(t, secure.Handshake())
			require.Equal(t, version, secure.ConnectionState().Version)
			require.Equal(t, round == 1, secure.ConnectionState().DidResume)
			_, err = io.WriteString(secure, "GET / HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n")
			require.NoError(t, err)
			response, err := io.ReadAll(secure)
			require.NoError(t, err)
			require.Contains(t, string(response), "200 OK")
			require.Contains(t, string(response), "tls-ready")
			secure.Close()
			want := rawJA3(t, firstHello(t, recorder.written.Bytes()))
			got := p.last(t)
			require.Equal(t, want, got.Raw)
			sum := md5.Sum([]byte(want))
			require.Equal(t, hex.EncodeToString(sum[:]), got.Hash)
		}
	}
}

func firstHello(t *testing.T, records []byte) []byte {
	t.Helper()
	var handshake []byte
	for len(records) >= 5 {
		size := int(binary.BigEndian.Uint16(records[3:5]))
		require.GreaterOrEqual(t, len(records), 5+size)
		if records[0] == 22 {
			handshake = append(handshake, records[5:5+size]...)
		}
		if len(handshake) >= 4 {
			n := int(handshake[1])<<16 | int(handshake[2])<<8 | int(handshake[3])
			if len(handshake) >= n+4 {
				require.Equal(t, byte(1), handshake[0])
				return handshake[4 : 4+n]
			}
		}
		records = records[5+size:]
	}
	t.Fatal("missing complete ClientHello")
	return nil
}

// M0-09：独立 Go 字节解析器，不调用 Lua 编码器生成预期值。
// Independent wire oracle; expected values never come from the Lua implementation.
func rawJA3(t *testing.T, hello []byte) string {
	t.Helper()
	r := bytes.NewReader(hello)
	next := func(n int) []byte {
		b := make([]byte, n)
		_, err := io.ReadFull(r, b)
		require.NoError(t, err)
		return b
	}
	u16 := func() int { return int(binary.BigEndian.Uint16(next(2))) }
	version := u16()
	next(32)
	next(int(next(1)[0]))
	words := func(b []byte) string {
		var result []string
		for len(b) > 0 {
			require.GreaterOrEqual(t, len(b), 2)
			v := binary.BigEndian.Uint16(b[:2])
			b = b[2:]
			if v&0x0f0f != 0x0a0a || byte(v>>8) != byte(v) {
				result = append(result, strconv.Itoa(int(v)))
			}
		}
		return strings.Join(result, "-")
	}
	ciphers := words(next(u16()))
	next(int(next(1)[0]))
	var extensions []string
	groups, points := "", ""
	if r.Len() > 0 {
		size := u16()
		require.Equal(t, size, r.Len())
		for r.Len() > 0 {
			kind := u16()
			data := next(u16())
			if kind&0x0f0f != 0x0a0a || byte(kind>>8) != byte(kind) {
				extensions = append(extensions, strconv.Itoa(kind))
			}
			if kind == 10 {
				require.Equal(t, int(binary.BigEndian.Uint16(data[:2])), len(data)-2)
				groups = words(data[2:])
			}
			if kind == 11 {
				require.Equal(t, int(data[0]), len(data)-1)
				var values []string
				for _, value := range data[1:] {
					values = append(values, strconv.Itoa(int(value)))
				}
				points = strings.Join(values, "-")
			}
		}
	}
	return strings.Join([]string{strconv.Itoa(version), ciphers, strings.Join(extensions, "-"), groups, points}, ",")
}

func be16(n int) []byte { return []byte{byte(n >> 8), byte(n)} }
func extension(kind int, data []byte) []byte {
	return append(append(be16(kind), be16(len(data))...), data...)
}

func (p *probe) checkRawHello(t *testing.T) {
	t.Helper()
	groups := extension(10, []byte{0, 6, 0x0a, 0x0a, 0, 29, 0, 23})
	points := extension(11, []byte{1, 0})
	unknown := extension(65000, []byte{1, 2, 3})
	grease := extension(0x1a1a, nil)
	ciphers := []byte{0x0a, 0x0a, 0xc0, 0x2f, 0, 0x2f}
	for i := 0; i < 130; i++ {
		ciphers = append(ciphers, be16(0x8000+i)...)
	}
	for index, ext := range [][]byte{nil, {}, bytes.Join([][]byte{grease, groups, unknown, points}, nil), bytes.Join([][]byte{points, unknown, groups, grease}, nil)} {
		body := append([]byte{3, 3}, make([]byte, 32)...)
		body = append(body, 0)
		body = append(body, be16(len(ciphers))...)
		body = append(body, ciphers...)
		body = append(body, 1, 0)
		if ext != nil {
			body = append(body, be16(len(ext))...)
			body = append(body, ext...)
		}
		want := rawJA3(t, body)
		handshake := append([]byte{1, byte(len(body) >> 16), byte(len(body) >> 8), byte(len(body))}, body...)
		before := p.last(t).Count
		conn, err := net.DialTimeout("tcp", p.tlsAddress, 3*time.Second)
		require.NoError(t, err)
		for len(handshake) > 0 {
			size := len(handshake)
			if index == 3 && size > 13 {
				size = 13
			}
			record := append([]byte{22, 3, 1}, be16(size)...)
			record = append(record, handshake[:size]...)
			_, err = conn.Write(record)
			require.NoError(t, err)
			handshake = handshake[size:]
		}
		conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		io.ReadAll(conn)
		conn.Close()
		got := p.last(t)
		require.Equal(t, before+1, got.Count)
		require.Equal(t, want, got.Raw)
		sum := md5.Sum([]byte(want))
		require.Equal(t, hex.EncodeToString(sum[:]), got.Hash)
	}
	// A malformed handshake must be rejected before the callback, without poisoning later handshakes.
	before := p.last(t).Count
	conn, err := net.DialTimeout("tcp", p.tlsAddress, 3*time.Second)
	require.NoError(t, err)
	_, err = conn.Write([]byte{22, 3, 1, 0, 5, 1, 0, 0, 1, 3})
	require.NoError(t, err)
	conn.SetReadDeadline(time.Now().Add(time.Second))
	io.ReadAll(conn)
	conn.Close()
	require.Equal(t, before, p.last(t).Count)
	p.checkTLS(t)
}
