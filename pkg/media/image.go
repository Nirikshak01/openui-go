package media

import (
	"bytes"
	"context"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	defaultFetchTimeout = 5 * time.Second
	maxImageBytes       = 8 << 20 // 8 MiB
	userAgent           = "openui-go/1.0 (Terminal UI Renderer; +https://github.com/openui-hackathon/openui-go)"
)

// ImageStatus reports the cache status of an image URL.
type ImageStatus int

const (
	StatusMissing ImageStatus = iota
	StatusLoading
	StatusReady
	StatusError
)

// ImageLoadedMsg is emitted by FetchCmd when an async image download completes.
type ImageLoadedMsg struct {
	URL          string
	RenderedANSI string
	Err          error
}

type renderKey struct {
	url     string
	cols    int
	maxRows int
}

type kittyPendingItem struct {
	seq       string
	expiresAt time.Time
}

// Cache is a thread-safe in-memory image decoder and terminal render cache
// supporting Kitty Graphics Protocol (Unicode placeholders) and TrueColor half-blocks.
type Cache struct {
	mu            sync.RWMutex
	decoded       map[string]image.Image
	rendered      map[renderKey]string
	kittyIDs      map[renderKey]uint32
	kittyUploaded map[uint32]bool
	pendingKitty  map[uint32]kittyPendingItem
	nextKittyID   uint32
	ForceHalfBlk  bool
	errors        map[string]string
	inFlight      map[string]bool
	client        *http.Client
}

// DefaultCache is the shared global image cache used by the renderer and TUI.
var DefaultCache = NewCache()

// NewCache creates an image cache with a 5-second HTTP timeout.
func NewCache() *Cache {
	return &Cache{
		decoded:       make(map[string]image.Image),
		rendered:      make(map[renderKey]string),
		kittyIDs:      make(map[renderKey]uint32),
		kittyUploaded: make(map[uint32]bool),
		pendingKitty:  make(map[uint32]kittyPendingItem),
		nextKittyID:   1000,
		errors:        make(map[string]string),
		inFlight:      make(map[string]bool),
		client:        &http.Client{Timeout: defaultFetchTimeout},
	}
}

// RegisterImage stores a pre-decoded image in the cache (useful for offline demos and tests).
func (c *Cache) RegisterImage(key string, img image.Image) {
	if key == "" || img == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.decoded[key] = img
	delete(c.errors, key)
	delete(c.inFlight, key)
	for rk := range c.rendered {
		if rk.url == key {
			delete(c.rendered, rk)
		}
	}
	for rk, id := range c.kittyIDs {
		if rk.url == key {
			delete(c.kittyUploaded, id)
		}
	}
}

// ActiveKittyPayloads returns pending Kitty virtual-placement uploads still within their
// 350ms flush window (preventing Bubble Tea's 16ms frame coalescer from dropping uploads).
func (c *Cache) ActiveKittyPayloads() (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.pendingKitty) == 0 {
		return "", false
	}
	now := time.Now()
	var out strings.Builder
	for id, item := range c.pendingKitty {
		if now.After(item.expiresAt) {
			delete(c.pendingKitty, id)
			continue
		}
		out.WriteString(item.seq)
	}
	return out.String(), len(c.pendingKitty) > 0
}

// DrainKittyPayloads returns and clears all pending Kitty upload sequences (handy in tests).
func (c *Cache) DrainKittyPayloads() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.pendingKitty) == 0 {
		return ""
	}
	var out strings.Builder
	for _, item := range c.pendingKitty {
		out.WriteString(item.seq)
	}
	c.pendingKitty = make(map[uint32]kittyPendingItem)
	return out.String()
}

// Status returns the current cache status for url without triggering a fetch.
func (c *Cache) Status(url string) ImageStatus {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if _, ok := c.decoded[url]; ok {
		return StatusReady
	}
	if _, ok := c.errors[url]; ok {
		return StatusError
	}
	if c.inFlight[url] {
		return StatusLoading
	}
	return StatusMissing
}

// MarkLoading marks a URL as currently fetching. Returns false if already ready, failed, or in-flight.
func (c *Cache) MarkLoading(url string) bool {
	if strings.TrimSpace(url) == "" {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.decoded[url]; ok {
		return false
	}
	if _, ok := c.errors[url]; ok {
		return false
	}
	if c.inFlight[url] {
		return false
	}
	c.inFlight[url] = true
	return true
}

// ClearError allows retrying a failed URL.
func (c *Cache) ClearError(url string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.errors, url)
}

// RenderCached returns cached TrueColor half-block ANSI art for url if available,
// otherwise a sleek placeholder banner.
func (c *Cache) RenderCached(url, alt string, cols, maxRows int) (string, ImageStatus) {
	if cols < 8 {
		cols = 8
	}
	if maxRows < 3 {
		maxRows = 3
	}
	u := strings.TrimSpace(url)
	if u == "" {
		return RenderPlaceholder(alt, u, cols, maxRows, "no image url"), StatusError
	}

	c.mu.RLock()
	rk := renderKey{url: u, cols: cols, maxRows: maxRows}
	if cached, ok := c.rendered[rk]; ok {
		c.mu.RUnlock()
		return cached, StatusReady
	}
	img, hasImg := c.decoded[u]
	errMsg, hasErr := c.errors[u]
	loading := c.inFlight[u]
	c.mu.RUnlock()

	if hasImg {
		useKitty := !c.ForceHalfBlk && SupportsKittyGraphics()
		if useKitty {
			b := img.Bounds()
			pCols, pRows := FitCellDimensions(b.Dx(), b.Dy(), cols, maxRows)
			c.mu.Lock()
			if cached, ok := c.rendered[rk]; ok {
				c.mu.Unlock()
				return cached, StatusReady
			}
			id, ok := c.kittyIDs[rk]
			if !ok {
				c.nextKittyID++
				if c.nextKittyID > 0x00FFFFFE {
					c.nextKittyID = 1000
				}
				id = c.nextKittyID
				c.kittyIDs[rk] = id
			}
			grid := KittyPlaceholderGrid(id, pCols, pRows)
			c.rendered[rk] = grid
			if !c.kittyUploaded[id] {
				c.kittyUploaded[id] = true
				if seq := EncodeKittyUpload(img, id, pCols, pRows); seq != "" {
					c.pendingKitty[id] = kittyPendingItem{
						seq:       seq,
						expiresAt: time.Now().Add(350 * time.Millisecond),
					}
				}
			}
			c.mu.Unlock()
			return grid, StatusReady
		}
		ansiStr := RenderHalfBlock(img, cols, maxRows)
		c.mu.Lock()
		c.rendered[rk] = ansiStr
		c.mu.Unlock()
		return ansiStr, StatusReady
	}
	if hasErr {
		return RenderPlaceholder(alt, u, cols, maxRows, errMsg), StatusError
	}
	if loading {
		return RenderPlaceholder(alt, u, cols, maxRows, "loading..."), StatusLoading
	}
	return RenderPlaceholder(alt, u, cols, maxRows, "queued..."), StatusMissing
}

// FetchAndDecode synchronously fetches (HTTP/HTTPS or local file) and decodes an image into cache.
func (c *Cache) FetchAndDecode(ctx context.Context, rawURL string) error {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return fmt.Errorf("empty image URL")
	}

	var data []byte
	var err error

	if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		data, err = c.fetchHTTP(ctx, u)
	} else {
		path := strings.TrimPrefix(u, "file://")
		data, err = os.ReadFile(path)
	}

	if err != nil {
		c.mu.Lock()
		delete(c.inFlight, u)
		c.errors[u] = shortErr(err)
		c.mu.Unlock()
		return err
	}

	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		c.mu.Lock()
		delete(c.inFlight, u)
		c.errors[u] = "unsupported image"
		c.mu.Unlock()
		return err
	}

	c.mu.Lock()
	delete(c.inFlight, u)
	delete(c.errors, u)
	c.decoded[u] = img
	c.mu.Unlock()
	return nil
}

func (c *Cache) fetchHTTP(ctx context.Context, u string) ([]byte, error) {
	reqCtx, cancel := context.WithTimeout(ctx, defaultFetchTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "image/webp,image/png,image/jpeg,image/*;q=0.8,*/*;q=0.5")

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxImageBytes))
}

// FetchCmd returns a Bubble Tea command that fetches and renders an image asynchronously.
func (c *Cache) FetchCmd(url string, cols, maxRows int) tea.Cmd {
	u := strings.TrimSpace(url)
	return func() tea.Msg {
		err := c.FetchAndDecode(context.Background(), u)
		if err != nil {
			return ImageLoadedMsg{URL: u, Err: err}
		}
		rendered, _ := c.RenderCached(u, "", cols, maxRows)
		return ImageLoadedMsg{URL: u, RenderedANSI: rendered}
	}
}

// RenderHalfBlock scales img preserving aspect ratio into at most cols x maxRows terminal cells
// and renders it using TrueColor ANSI foreground/background colors with Unicode upper-half blocks (▀).
func RenderHalfBlock(img image.Image, cols, maxRows int) string {
	if img == nil {
		return ""
	}
	if cols < 2 {
		cols = 2
	}
	if maxRows < 1 {
		maxRows = 1
	}

	srcBounds := img.Bounds()
	srcW := srcBounds.Dx()
	srcH := srcBounds.Dy()
	if srcW <= 0 || srcH <= 0 {
		return ""
	}

	// Each terminal character cell holds 1 column x 2 vertical pixels.
	maxPxW := cols
	maxPxH := maxRows * 2

	targetW := maxPxW
	targetH := int(float64(srcH) * (float64(targetW) / float64(srcW)))
	if targetH > maxPxH {
		targetH = maxPxH
		targetW = int(float64(srcW) * (float64(targetH) / float64(srcH)))
	}
	if targetW < 2 {
		targetW = 2
	}
	if targetH < 2 {
		targetH = 2
	}
	// Ensure even pixel height so every terminal row has top + bottom pixels.
	if targetH%2 != 0 {
		targetH++
		if targetH > maxPxH && targetH >= 4 {
			targetH -= 2
		}
	}

	dst := image.NewNRGBA(image.Rect(0, 0, targetW, targetH))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, srcBounds, draw.Over, nil)

	// Composite alpha onto card dark surface (#181B22)
	const bgR, bgG, bgB = 24, 27, 34

	var out strings.Builder
	rows := targetH / 2
	out.Grow(rows * targetW * 24)

	for r := 0; r < rows; r++ {
		if r > 0 {
			out.WriteByte('\n')
		}
		yTop := r * 2
		yBot := yTop + 1

		prevFgR, prevFgG, prevFgB := -1, -1, -1
		prevBgR, prevBgG, prevBgB := -1, -1, -1

		for x := 0; x < targetW; x++ {
			tr, tg, tb := blendOver(dst.NRGBAAt(x, yTop), bgR, bgG, bgB)
			br, bg, bb := blendOver(dst.NRGBAAt(x, yBot), bgR, bgG, bgB)

			if tr != prevFgR || tg != prevFgG || tb != prevFgB {
				fmt.Fprintf(&out, "\x1b[38;2;%d;%d;%dm", tr, tg, tb)
				prevFgR, prevFgG, prevFgB = tr, tg, tb
			}
			if br != prevBgR || bg != prevBgG || bb != prevBgB {
				fmt.Fprintf(&out, "\x1b[48;2;%d;%d;%dm", br, bg, bb)
				prevBgR, prevBgG, prevBgB = br, bg, bb
			}
			out.WriteString("▀")
		}
		out.WriteString("\x1b[0m")
	}
	return out.String()
}

func blendOver(c color.NRGBA, bgR, bgG, bgB int) (int, int, int) {
	if c.A == 255 {
		return int(c.R), int(c.G), int(c.B)
	}
	if c.A == 0 {
		return bgR, bgG, bgB
	}
	a := int(c.A)
	inv := 255 - a
	r := (int(c.R)*a + bgR*inv) / 255
	g := (int(c.G)*a + bgG*inv) / 255
	b := (int(c.B)*a + bgB*inv) / 255
	return r, g, b
}

// RenderPlaceholder draws a styled fallback banner when an image is loading or unavailable.
func RenderPlaceholder(alt, url string, cols, rows int, status string) string {
	if cols < 12 {
		cols = 12
	}
	if rows < 3 {
		rows = 3
	}
	if rows > 8 {
		rows = 8
	}

	accent := accentForKey(alt + "|" + url)
	label := strings.TrimSpace(alt)
	if label == "" {
		label = "Image"
	}
	initials := makeInitials(label)

	innerW := cols - 4
	if innerW < 8 {
		innerW = 8
	}
	if runewidth.StringWidth(label) > innerW {
		label = runewidth.Truncate(label, innerW, "…")
	}

	badge := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#111318")).
		Background(accent).
		Bold(true).
		Padding(0, 1).
		Render(initials)

	titleLine := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#E2E6F0")).
		Bold(true).
		Render(label)

	statusStr := status
	if statusStr == "" {
		statusStr = "preview"
	}
	if runewidth.StringWidth(statusStr) > innerW {
		statusStr = runewidth.Truncate(statusStr, innerW, "…")
	}
	statusLine := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#7A8299")).
		Italic(true).
		Render("🖼  " + statusStr)

	body := badge + "\n" + titleLine + "\n" + statusLine

	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(accent).
		Background(lipgloss.Color("#181B22")).
		Align(lipgloss.Center).
		Width(cols - 2).
		Height(rows).
		Padding(0, 1).
		Render(body)
}

func accentForKey(s string) lipgloss.Color {
	palette := []lipgloss.Color{
		lipgloss.Color("#7AA2F7"),
		lipgloss.Color("#BB9AF7"),
		lipgloss.Color("#7DCFFF"),
		lipgloss.Color("#9ECE6A"),
		lipgloss.Color("#E0AF68"),
		lipgloss.Color("#F7768E"),
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return palette[int(h.Sum32())%len(palette)]
}

func makeInitials(label string) string {
	words := strings.Fields(label)
	if len(words) == 0 {
		return "IMG"
	}
	var b strings.Builder
	for _, w := range words {
		runes := []rune(w)
		if len(runes) > 0 {
			b.WriteRune(runes[0])
		}
		if b.Len() >= 3 {
			break
		}
	}
	res := strings.ToUpper(b.String())
	if res == "" {
		return "IMG"
	}
	return res
}

func shortErr(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	if strings.Contains(s, "DeadlineExceeded") || strings.Contains(s, "timeout") {
		return "timed out"
	}
	if len(s) > 28 {
		return s[:27] + "…"
	}
	return s
}

// GenerateGradientPoster builds a rich procedural RGBA poster image for offline demos and tests.
func GenerateGradientPoster(title string, w, h int) image.Image {
	if w < 16 {
		w = 16
	}
	if h < 16 {
		h = 16
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	hasher := fnv.New32a()
	_, _ = hasher.Write([]byte(title))
	seed := hasher.Sum32()

	r1 := uint8(40 + (seed & 0x7F))
	g1 := uint8(60 + ((seed >> 8) & 0x7F))
	b1 := uint8(110 + ((seed >> 16) & 0x7F))
	r2 := uint8(130 + ((seed >> 4) & 0x7F))
	g2 := uint8(70 + ((seed >> 12) & 0x7F))
	b2 := uint8(150 + ((seed >> 20) & 0x5F))

	for y := 0; y < h; y++ {
		ty := float64(y) / float64(h-1)
		for x := 0; x < w; x++ {
			tx := float64(x) / float64(w-1)
			mix := (tx*0.45 + ty*0.55)
			r := uint8(float64(r1)*(1-mix) + float64(r2)*mix)
			g := uint8(float64(g1)*(1-mix) + float64(g2)*mix)
			b := uint8(float64(b1)*(1-mix) + float64(b2)*mix)
			// Subtle geometric diagonal highlight band
			if (x+y)%17 < 2 {
				if r < 235 {
					r += 20
				}
				if g < 235 {
					g += 20
				}
				if b < 235 {
					b += 20
				}
			}
			img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: 255})
		}
	}
	return img
}
