package media

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
)

func TestRenderHalfBlockPreservesAspectAndResets(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 20, 10))
	for y := 0; y < 10; y++ {
		for x := 0; x < 20; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 12), G: uint8(y * 25), B: 180, A: 255})
		}
	}

	out := RenderHalfBlock(img, 20, 8)
	if !strings.Contains(out, "\x1b[38;2;") || !strings.Contains(out, "\x1b[48;2;") {
		t.Fatalf("expected 24-bit ANSI fg/bg sequences in output")
	}
	if !strings.Contains(out, "▀") {
		t.Fatalf("expected Unicode upper-half block character")
	}
	lines := strings.Split(out, "\n")
	if len(lines) < 3 || len(lines) > 8 {
		t.Fatalf("expected 3..8 lines for 20x10 image in 20x8 budget, got %d", len(lines))
	}
	for i, line := range lines {
		if !strings.HasSuffix(line, "\x1b[0m") {
			t.Fatalf("line %d missing ANSI reset", i)
		}
		w := runewidth.StringWidth(ansi.Strip(line))
		if w != 20 {
			t.Fatalf("line %d expected width 20, got %d", i, w)
		}
	}
}

func TestCacheAsyncFetchAndFallback(t *testing.T) {
	img := GenerateGradientPoster("Solo Leveling", 24, 32)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ok.png" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(buf.Bytes())
			return
		}
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer srv.Close()

	cache := NewCache()
	cache.ForceHalfBlk = true
	okURL := srv.URL + "/ok.png"

	// Before fetch: placeholder + StatusMissing
	ph, st := cache.RenderCached(okURL, "Solo Leveling", 28, 6)
	if st != StatusMissing || !strings.Contains(ansi.Strip(ph), "Solo Leveling") {
		t.Fatalf("expected missing placeholder with title, got status=%v view=%q", st, ph)
	}
	if !cache.MarkLoading(okURL) {
		t.Fatalf("expected MarkLoading to succeed first time")
	}
	if cache.MarkLoading(okURL) {
		t.Fatalf("expected MarkLoading to deduplicate second call")
	}

	if err := cache.FetchAndDecode(context.Background(), okURL); err != nil {
		t.Fatalf("FetchAndDecode failed: %v", err)
	}
	rendered, st := cache.RenderCached(okURL, "Solo Leveling", 28, 8)
	if st != StatusReady || !strings.Contains(rendered, "▀") {
		t.Fatalf("expected ready half-block render, got status=%v", st)
	}

	// Failed URL produces non-empty fallback placeholder
	badURL := srv.URL + "/missing.png"
	if err := cache.FetchAndDecode(context.Background(), badURL); err == nil {
		t.Fatalf("expected error for 404 URL")
	}
	fb, st := cache.RenderCached(badURL, "Frieren", 28, 6)
	if st != StatusError || !strings.Contains(ansi.Strip(fb), "Frieren") {
		t.Fatalf("expected error fallback placeholder, got status=%v", st)
	}

	// Concurrent reads under -race
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = cache.RenderCached(okURL, "Solo Leveling", 28, 8)
		}()
	}
	wg.Wait()
}

func TestKittyVirtualPlacementAndPlaceholders(t *testing.T) {
	t.Setenv("OPENUI_IMAGE_MODE", "kitty")
	cache := NewCache()
	cache.RegisterImage("mem://k.png", GenerateGradientPoster("Service Map", 40, 40))

	grid, st := cache.RenderCached("mem://k.png", "Service Map", 20, 10)
	if st != StatusReady {
		t.Fatalf("expected StatusReady, got %v", st)
	}
	if !strings.Contains(grid, "\U0010EEEE") {
		t.Fatalf("expected U+10EEEE Kitty Unicode placeholders")
	}
	payload := cache.DrainKittyPayloads()
	if !strings.Contains(payload, "\x1b_Ga=T,U=1,") || !strings.Contains(payload, ",f=100,") {
		t.Fatalf("expected Kitty virtual placement PNG upload sequence, got %q", payload)
	}
	if again := cache.DrainKittyPayloads(); again != "" {
		t.Fatalf("expected second DrainKittyPayloads to be empty, got %d bytes", len(again))
	}
}
