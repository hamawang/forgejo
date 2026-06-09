package lfs

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestGetCapability(t *testing.T) {
	assert.Equal(t, "version=1\n", string(getCapabilityAdvertisement()))
}

func TestCheckVersionCommand(t *testing.T) {
	assert.False(t, checkVersionCommand([]byte("version 2\n")))
	assert.True(t, checkVersionCommand([]byte("version 1\n")))
}
