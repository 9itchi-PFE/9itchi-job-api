package core

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

type fakeSource struct{}

func (fakeSource) Name() string                            { return "fake" }
func (fakeSource) Fetch(context.Context) ([]RawJob, error) { return nil, nil }

func TestSourceRegistry(t *testing.T) {
	r := NewSourceRegistry()
	_, ok := r.Get("fake")
	assert.False(t, ok)
	r.Register(nil)
	r.Register(fakeSource{})
	s, ok := r.Get("fake")
	assert.True(t, ok)
	assert.Equal(t, "fake", s.Name())
}
