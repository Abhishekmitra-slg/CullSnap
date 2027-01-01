//go:build linux || darwin

package connect

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestOnlyThisUser(t *testing.T) {
	assert.NoError(t, sameUser(501, 501))
	assert.Error(t, sameUser(0, 501))
	assert.Error(t, sameUser(502, 501))
}
