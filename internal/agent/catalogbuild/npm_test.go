package catalogbuild

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const lockFile = `{"lockfileVersion":3,"packages":{
 "":{"name":"x"},
 "node_modules/a":{"version":"1.0.0","resolved":"https://registry.npmjs.org/a/-/a.tgz","integrity":"sha512-x"},
 "node_modules/@s/b-linux":{"name":"@s/b","version":"1.0.0-linux","resolved":"https://registry.npmjs.org/b.tgz","integrity":"sha512-x","os":["linux"],"cpu":["x64"],"libc":["glibc"]},
 "node_modules/@s/b-musl":{"version":"1.0.0","resolved":"https://registry.npmjs.org/m.tgz","integrity":"sha512-x","os":["linux"],"libc":["musl"]},
 "node_modules/a/node_modules/@s/not-win":{"version":"2.0.0","resolved":"https://registry.npmjs.org/n.tgz","integrity":"sha512-x","os":["!win32"]},
 "node_modules/dev":{"version":"1.0.0","dev":true},
 "node_modules/a/node_modules/in":{"version":"1.0.0","inBundle":true}
}}`

func names(packages []Locked) []string {
	var out []string
	for i := range packages {
		out = append(out, packages[i].PackageName())
	}
	return out
}

func TestLock(t *testing.T) {
	packages, err := ParseLock([]byte(lockFile))
	require.NoError(t, err)
	tests := map[string][]string{
		"linux/amd64":   {"@s/b", "a", "@s/not-win"},
		"linux/arm64":   {"a", "@s/not-win"},
		"darwin/arm64":  {"a", "@s/not-win"},
		"windows/amd64": {"a"},
	}
	for platform, want := range tests {
		selected, err := For(packages, platform)
		require.NoError(t, err)
		assert.Equal(t, want, names(selected), platform)
	}
	_, err = For(packages, "plan9/386")
	assert.Error(t, err)
}

func TestParseLockRefuses(t *testing.T) {
	for name, pkg := range map[string]string{
		"git":          `{"version":"1","resolved":"git+ssh://x","integrity":"sha512-x"}`,
		"other host":   `{"version":"1","resolved":"https://example.com/a.tgz","integrity":"sha512-x"}`,
		"weak digest":  `{"version":"1","resolved":"https://registry.npmjs.org/a.tgz","integrity":"sha1-x"}`,
		"linked":       `{"version":"1","link":true}`,
		"no integrity": `{"version":"1","resolved":"https://registry.npmjs.org/a.tgz"}`,
	} {
		_, err := ParseLock([]byte(`{"lockfileVersion":3,"packages":{"node_modules/a":` + pkg + `}}`))
		assert.Error(t, err, name)
	}
	_, err := ParseLock([]byte(`{"lockfileVersion":1}`))
	assert.Error(t, err)
}

func TestCheckAge(t *testing.T) {
	now := time.Date(2030, 1, 10, 0, 0, 0, 0, time.UTC)
	assert.NoError(t, CheckAge("a", "1", now.Add(-MinimumAge), now))
	assert.Error(t, CheckAge("a", "1", now.Add(-MinimumAge+time.Minute), now))
	assert.Error(t, CheckAge("a", "1", time.Time{}, now))
}

func TestCheckSignature(t *testing.T) {
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	public, err := x509.MarshalPKIXPublicKey(&private.PublicKey)
	require.NoError(t, err)
	keys := []Key{{ID: "k", Key: base64.StdEncoding.EncodeToString(public)}}
	sum := sha256.Sum256([]byte("a@1:sha512-x"))
	signed, err := ecdsa.SignASN1(rand.Reader, private, sum[:])
	require.NoError(t, err)
	signatures := []Signature{{KeyID: "k", Sig: base64.StdEncoding.EncodeToString(signed)}}

	assert.NoError(t, CheckSignature(keys, signatures, "a", "1", "sha512-x"))
	assert.Error(t, CheckSignature(keys, signatures, "a", "1", "sha512-y"))
	assert.Error(t, CheckSignature(nil, signatures, "a", "1", "sha512-x"))
	assert.Error(t, CheckSignature(keys, nil, "a", "1", "sha512-x"))
}

func TestDigest(t *testing.T) {
	sum := sha512.Sum512([]byte("x"))
	got, err := Digest("sha512-" + base64.StdEncoding.EncodeToString(sum[:]))
	require.NoError(t, err)
	assert.Len(t, got, 128)
	_, err = Digest("sha512-YQ==")
	assert.Error(t, err)
}
