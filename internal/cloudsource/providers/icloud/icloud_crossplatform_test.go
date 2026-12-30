package icloud

import (
	"context"
	"cullsnap/internal/cloudsource"
	"path/filepath"
	"testing"
)

func TestProviderStub_ID(t *testing.T) {
	p := New(nil)
	if p.ID() != "icloud" {
		t.Errorf("ID = %q, want %q", p.ID(), "icloud")
	}
}

func TestProviderStub_DisplayName(t *testing.T) {
	p := New(nil)
	if p.DisplayName() != "iCloud Photos" {
		t.Errorf("DisplayName = %q, want %q", p.DisplayName(), "iCloud Photos")
	}
}

func TestProviderStub_IsAvailable(t *testing.T) {
	p := New(nil)
	// On non-darwin: false. On darwin: true or false depending on system.
	// Just verify no panic.
	_ = p.IsAvailable()
}

func TestProviderStub_IsAuthenticated(t *testing.T) {
	p := New(nil)
	_ = p.IsAuthenticated()
}

func TestProviderStub_Disconnect(t *testing.T) {
	p := New(nil)
	err := p.Disconnect()
	if err != nil {
		t.Errorf("Disconnect error: %v", err)
	}
}

func TestProviderStub_Authenticate(t *testing.T) {
	p := New(nil)
	// On non-darwin, this should return an error.
	// On darwin, behavior depends on system state.
	// Just verify no panic.
	_ = p.Authenticate(context.Background())
}

// TestProvider_CancelledContext covers the calls that reach Photos.app on macOS.
// They use a cancelled context because a live one opens Photos and waits forever
// for a permission dialog when nobody is there to answer it.
func TestProvider_CancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	p := New(nil)
	media := cloudsource.RemoteMedia{ID: "test", Filename: "test.jpg"}
	localPath := filepath.Join(t.TempDir(), "test.jpg")

	tests := []struct {
		name string
		call func() error
	}{
		{"ListAlbums", func() error {
			_, err := p.ListAlbums(ctx)
			return err
		}},
		{"ListMediaInAlbum", func() error {
			_, err := p.ListMediaInAlbum(ctx, "test-album")
			return err
		}},
		{"Download", func() error {
			return p.Download(ctx, media, localPath, nil)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.call(); err == nil {
				t.Error("expected an error when the context is already cancelled")
			}
		})
	}
}

func TestProviderImplementsCloudSourceInterface(t *testing.T) {
	var _ cloudsource.CloudSource = (*Provider)(nil)
}

func TestProviderImplementsSequentialDownloader(t *testing.T) {
	var _ cloudsource.SequentialDownloader = (*Provider)(nil)
}
