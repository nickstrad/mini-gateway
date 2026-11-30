package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/nickstrad/mini-gateway/internal/mgctl"
	"github.com/nickstrad/mini-gateway/internal/testclient"
)

const (
	pgImage         = "postgres:17"
	pgPort          = "5432"
	pgDatabase      = "app"
	pgSuperPass     = "zgw-bench-super-pw"
	backendUser     = "gateway"
	backendPass     = "zgw-bench-gateway-pw"
	tenantPass      = "zgw-bench-tenant-pw"
	certName        = "zgw-bench-pg"
	certValidity    = 48 * time.Hour
	readyAttempts   = 240
	readyPause      = 250 * time.Millisecond
	queryTimeout    = 30 * time.Second
	benchKeys       = 1000
	hotKey          = "khot"
	tenantRoles     = 8
	sharedBuffers   = "32MB"
	pgMaxConns      = 200
	stalledRelation = "bench_one"
)

type pgEnv struct {
	container string
	dir       string
	caFile    string
	certFile  string
	keyFile   string
	addr      string
	cgroup    string
	keyType   string
	settings  map[string]string
}

type ca struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	pem  []byte
}

func newCA() (*ca, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(now.UnixNano()), Subject: pkix.Name{CommonName: "mini-gateway bench CA"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(certValidity), IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	return &ca{cert: cert, key: key, pem: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})}, nil
}

func (c *ca) issue(names ...string) ([]byte, []byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(now.UnixNano() + 1), Subject: pkix.Name{CommonName: names[0]},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(certValidity), KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	for _, n := range names {
		if ip := net.ParseIP(n); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, n)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, c.cert, &key.PublicKey, c.key)
	if err != nil {
		return nil, nil, err
	}
	kd, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kd}), nil
}

func startPostgres(container, dir string) (*pgEnv, error) {
	e := &pgEnv{container: container, dir: dir, caFile: filepath.Join(dir, "ca.crt"), certFile: filepath.Join(dir, "server.crt"),
		keyFile: filepath.Join(dir, "server.key"), keyType: "ECDSA P-256"}
	authority, err := newCA()
	if err != nil {
		return e, err
	}
	cert, key, err := authority.issue(certName, "localhost", "127.0.0.1")
	if err != nil {
		return e, err
	}
	for p, b := range map[string][]byte{e.caFile: authority.pem, e.certFile: cert, e.keyFile: key} {
		if err := os.WriteFile(p, b, 0o600); err != nil {
			return e, err
		}
	}
	if err := os.Chmod(e.caFile, 0o644); err != nil {
		return e, err
	}
	if err := os.Chmod(e.certFile, 0o644); err != nil {
		return e, err
	}
	e.settings = map[string]string{"image": pgImage, "max_connections": strconv.Itoa(pgMaxConns), "shared_buffers": sharedBuffers,
		"ssl": "on", "auth": "scram-sha-256", "shared_preload_libraries": "pg_stat_statements", "path": "bridge"}
	script := "cp /certs/server.crt /certs/server.key /tmp/ && chown postgres /tmp/server.crt /tmp/server.key && chmod 600 /tmp/server.key && " +
		"exec docker-entrypoint.sh postgres -c ssl=on -c ssl_cert_file=/tmp/server.crt -c ssl_key_file=/tmp/server.key " +
		"-c shared_preload_libraries=pg_stat_statements -c max_connections=" + strconv.Itoa(pgMaxConns) + " -c shared_buffers=" + sharedBuffers
	run := exec.Command("docker", "run", "-d", "--rm", "--name", container,
		"-e", "POSTGRES_PASSWORD="+pgSuperPass, "-e", "POSTGRES_HOST_AUTH_METHOD=scram-sha-256",
		"-e", "POSTGRES_INITDB_ARGS=--auth-host=scram-sha-256", "-e", "POSTGRES_DB="+pgDatabase,
		"-v", dir+":/certs:ro", "--entrypoint", "bash", pgImage, "-c", script)
	if out, err := run.CombinedOutput(); err != nil {
		return e, fmt.Errorf("docker run: %v: %s", err, out)
	}
	out, err := exec.Command("docker", "inspect", "--format", "{{.Id}} {{range .NetworkSettings.Networks}}{{.IPAddress}} {{end}}", container).Output()
	if err != nil {
		return e, fmt.Errorf("docker inspect: %v", err)
	}
	f := strings.Fields(string(out))
	if len(f) < 2 || net.ParseIP(f[1]) == nil {
		return e, fmt.Errorf("docker inspect: no bridge address in %q", out)
	}
	e.addr = net.JoinHostPort(f[1], pgPort)
	e.cgroup = filepath.Join("/sys/fs/cgroup/system.slice", "docker-"+f[0]+".scope", "cpu.stat")
	if _, err := os.Stat(e.cgroup); err != nil {
		return e, fmt.Errorf("the container's cgroup v2 cpu.stat is not at %s: %v", e.cgroup, err)
	}
	if err := e.waitReady(); err != nil {
		return e, err
	}
	return e, e.exec(setupSQL()...)
}

func (e *pgEnv) stop() error {
	if e.container == "" {
		return nil
	}
	out, err := exec.Command("docker", "rm", "-f", "-v", e.container).CombinedOutput()
	if err != nil && !strings.Contains(string(out), "No such container") {
		return fmt.Errorf("docker rm: %v: %s", err, out)
	}
	return nil
}

func (e *pgEnv) waitReady() error {
	var last error
	for i := 0; i < readyAttempts; i++ {
		s, err := e.super()
		if err == nil {
			_, err = s.query("SELECT 1")
			s.close()
			if err == nil {
				return nil
			}
		}
		last = err
		time.Sleep(readyPause)
	}
	logs, _ := exec.Command("docker", "logs", "--tail", "20", e.container).CombinedOutput()
	return fmt.Errorf("postgres did not become ready: %v\n%s", last, logs)
}

type pgConn struct {
	nc   net.Conn
	sess *mgctl.Session
}

func nonce() string {
	b := make([]byte, 18)
	_, _ = rand.Read(b)
	return base64.StdEncoding.EncodeToString(b)
}

func (e *pgEnv) super() (*pgConn, error) {
	nc, err := net.DialTimeout("tcp", e.addr, queryTimeout)
	if err != nil {
		return nil, err
	}
	_ = nc.SetDeadline(time.Now().Add(queryTimeout))
	s, err := mgctl.Login(nc, mgctl.Credentials{User: "postgres", Password: pgSuperPass, Database: pgDatabase}, nil, nonce())
	if err != nil {
		_ = nc.Close()
		return nil, err
	}
	return &pgConn{nc: nc, sess: s}, nil
}

func (c *pgConn) query(sql string) (mgctl.Reply, error) {
	_ = c.nc.SetDeadline(time.Now().Add(queryTimeout))
	if err := c.sess.Write(testclient.EncodeQuery(nil, sql)); err != nil {
		return mgctl.Reply{}, err
	}
	r, err := c.sess.Receive()
	if err != nil {
		return r, err
	}
	if r.Err != nil {
		return r, fmt.Errorf("%s: %s %s", sql, r.Err.Code, r.Err.Message)
	}
	return r, nil
}

func (c *pgConn) close() { _ = c.nc.Close() }

func (c *pgConn) value(sql string) (int64, error) {
	r, err := c.query(sql)
	if err != nil {
		return 0, err
	}
	if len(r.Rows) != 1 || len(r.Rows[0]) != 1 {
		return 0, fmt.Errorf("%s: want one value, got %v", sql, r.Rows)
	}
	if r.Rows[0][0] == "" {
		return 0, nil
	}
	return strconv.ParseInt(r.Rows[0][0], 10, 64)
}

func (e *pgEnv) exec(sqls ...string) error {
	c, err := e.super()
	if err != nil {
		return err
	}
	defer c.close()
	for _, s := range sqls {
		if _, err := c.query(s); err != nil {
			return err
		}
	}
	return nil
}

func setupSQL() []string {
	out := []string{
		"CREATE EXTENSION IF NOT EXISTS pg_stat_statements",
		"CREATE ROLE " + backendUser + " LOGIN PASSWORD '" + backendPass + "'",
		"GRANT pg_read_all_stats TO " + backendUser,
		"CREATE TABLE kv (k text PRIMARY KEY, v text NOT NULL)",
		"CREATE TABLE " + stalledRelation + " (id int)",
		"CREATE VIEW bench_kv AS SELECT k, v FROM kv, (SELECT pg_sleep(0.01)) s",
		"CREATE VIEW bench_slow AS SELECT k, v FROM kv, (SELECT pg_sleep(0.02)) s",
		"CREATE VIEW bench_hot AS SELECT k, v FROM kv, (SELECT pg_sleep(0.2)) s",
	}
	grants := "GRANT SELECT, UPDATE ON kv TO " + backendUser + "; GRANT SELECT ON " + stalledRelation + ", bench_kv, bench_slow, bench_hot TO " + backendUser
	out = append(out, strings.Split(grants, "; ")...)
	for i := 0; i < tenantRoles; i++ {
		role := tenantName(i)
		out = append(out, "CREATE ROLE "+role+" LOGIN PASSWORD '"+tenantPass+"'",
			"GRANT SELECT, UPDATE ON kv TO "+role, "GRANT SELECT ON "+stalledRelation+", bench_kv, bench_slow, bench_hot TO "+role)
	}
	return out
}

func tenantName(i int) string { return "tenant" + strconv.Itoa(i) }

func (e *pgEnv) reseed() error {
	sqls := []string{"TRUNCATE kv", "TRUNCATE " + stalledRelation, "INSERT INTO " + stalledRelation + " VALUES (1)",
		"INSERT INTO kv SELECT 'k' || g, 'v' || g FROM generate_series(1, " + strconv.Itoa(benchKeys) + ") g",
		"SELECT pg_stat_statements_reset()", "SELECT pg_stat_reset()", "CHECKPOINT"}
	return e.exec(sqls...)
}

var errNoBackends = errors.New("no backend count")

func (c *pgConn) backends() (int64, error) {
	return c.value("SELECT count(*) FROM pg_stat_activity WHERE backend_type = 'client backend' AND usename <> 'postgres'")
}

func (c *pgConn) calls(prefix string) (int64, error) {
	return c.value("SELECT coalesce(sum(calls), 0) FROM pg_stat_statements WHERE query LIKE '" + prefix + "%'")
}
