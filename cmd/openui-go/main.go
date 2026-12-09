package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
	"github.com/openui-hackathon/openui-go/pkg/gateway"
	"github.com/openui-hackathon/openui-go/pkg/media"
	"github.com/openui-hackathon/openui-go/pkg/parser"
	"github.com/openui-hackathon/openui-go/pkg/renderer"
	"github.com/openui-hackathon/openui-go/pkg/scraper"
	"github.com/openui-hackathon/openui-go/pkg/state"
)

type inputMode int

const (
	modeNormal inputMode = iota
	modePrompt
	modeEditInput
	modeSelectPicker
	modeModal
)

type streamDeltaMsg struct {
	streamID int
	delta    string
}

type streamDoneMsg struct {
	streamID int
}

type streamErrMsg struct {
	streamID int
	err      error
}

type flashClearMsg struct {
	seq int
}

type kittyFlushDoneMsg struct{}

type scrapeDoneMsg struct {
	streamID    int
	userText    string
	enrichedCtx string
	sources     []string
}

type queryResultMsg struct {
	streamID int
	queryID  string
	sig      string
	result   any
	err      error
}

type model struct {
	demoMode     bool
	allowExec    bool
	noScrape     bool
	gwClient     *gateway.Client
	messages     []gateway.Message
	extraContext string

	streamParser     *parser.StreamParser
	stateStore       *state.Store
	renderCtx        *renderer.RenderContext
	renderOut        renderer.RenderOutput
	vp               viewport.Model
	focusIdx         int
	rawMode          bool
	showHelp         bool
	streaming        bool
	scraping         bool
	streamID         int
	cancelStream     context.CancelFunc
	streamCh         chan tea.Msg
	queryFetchedSig  map[string]string
	errMsg           string
	statusToast      string
	activeFlashID    string
	flashSeq         int
	width            int
	height           int
	mode             inputMode
	promptInput      textinput.Model
	editInput        textinput.Model
	editTarget       renderer.Focusable
	selectTarget     renderer.Focusable
	selectCursor     int
	modalActionIdx   int
	modalActions     []modalBtn
	validationErrors map[string]string
	pendingInitCmds  []tea.Cmd
}

type modalBtn struct {
	label string
	kind  string // "close", "copy", "open_url"
	arg   string
}

func newModel(demoMode, allowExec, noScrape bool, initialPrompt, modelID, pipedCtx string) *model {
	gw := gateway.NewClient("", "", modelID)

	pInput := textinput.New()
	pInput.Placeholder = "Ask for any UI, ops dashboard, anime/movie catalog, or paste a URL..."
	pInput.CharLimit = 2000
	pInput.Prompt = "Prompt > "

	eInput := textinput.New()
	eInput.CharLimit = 1000
	eInput.Prompt = "✎ "

	sp := parser.NewStreamParser()
	st := state.NewStore(sp.State)
	vp := viewport.New(96, 28)

	m := &model{
		demoMode:         demoMode,
		allowExec:        allowExec,
		noScrape:         noScrape,
		gwClient:         gw,
		extraContext:     pipedCtx,
		streamParser:     sp,
		stateStore:       st,
		vp:               vp,
		promptInput:      pInput,
		editInput:        eInput,
		queryFetchedSig:  make(map[string]string),
		validationErrors: make(map[string]string),
		width:            96,
		height:           32,
	}
	m.renderCtx = &renderer.RenderContext{
		Width:            88,
		State:            m.streamParser.State,
		FormState:        m.stateStore.FormState,
		PageFields:       m.stateStore.PageFields,
		ValidationErrors: m.validationErrors,
		ImageCache:       media.DefaultCache,
	}
	if demoMode {
		if cmd := m.startDemoStream(buildDemoDashboard()); cmd != nil {
			m.pendingInitCmds = append(m.pendingInitCmds, cmd)
		}
	} else if initialPrompt != "" || pipedCtx != "" {
		prompt := initialPrompt
		if prompt == "" {
			prompt = "Analyze the piped input below and build an interactive dashboard."
		}
		if cmd := m.startGatewayPrompt(prompt); cmd != nil {
			m.pendingInitCmds = append(m.pendingInitCmds, cmd)
		}
	} else {
		m.mode = modePrompt
		m.promptInput.Focus()
		m.streamParser.Push(`root = Card([CardHeader("openui-go — Native Terminal Generative UI", "Type any prompt below (press Enter) or launch the offline TrueColor demo"), Buttons([Button("Launch Offline Demo", @ToAssistant("demo", { scene: "dashboard" }))], "row")])`)
		m.streamParser.Finish()
		m.rerender()
	}
	return m
}

func (m *model) Init() tea.Cmd {
	cmds := append([]tea.Cmd(nil), m.pendingInitCmds...)
	m.pendingInitCmds = nil
	if m.mode == modePrompt {
		cmds = append(cmds, textinput.Blink)
	}
	return tea.Batch(cmds...)
}

func waitForStreamMsg(ch chan tea.Msg) tea.Cmd {
	if ch == nil {
		return nil
	}
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return msg
	}
}

func (m *model) cancelActiveStream() {
	if m.cancelStream != nil {
		m.cancelStream()
		m.cancelStream = nil
	}
	m.streaming = false
}

func (m *model) resetParserForNewStream() {
	m.cancelActiveStream()
	m.streamID++
	m.streamParser = parser.NewStreamParser()
	m.stateStore = state.NewStore(m.streamParser.State)
	m.queryFetchedSig = make(map[string]string)
	m.validationErrors = make(map[string]string)
	m.focusIdx = 0
	m.vp.SetYOffset(0)
	m.errMsg = ""
	m.statusToast = ""
	m.streaming = true
	m.renderCtx = &renderer.RenderContext{
		Width:            maxInt(40, m.width-6),
		State:            m.streamParser.State,
		FormState:        m.stateStore.FormState,
		PageFields:       m.stateStore.PageFields,
		ValidationErrors: m.validationErrors,
		ImageCache:       media.DefaultCache,
	}
	m.rerender()
}

func (m *model) startDemoStream(program string) tea.Cmd {
	m.resetParserForNewStream()
	sid := m.streamID
	ctx, cancel := context.WithCancel(context.Background())
	m.cancelStream = cancel
	ch := make(chan tea.Msg, 64)
	m.streamCh = ch

	go func() {
		defer close(ch)
		const chunkSize = 48
		for i := 0; i < len(program); i += chunkSize {
			select {
			case <-ctx.Done():
				return
			case <-time.After(10 * time.Millisecond):
			}
			end := i + chunkSize
			if end > len(program) {
				end = len(program)
			}
			ch <- streamDeltaMsg{streamID: sid, delta: program[i:end]}
		}
		ch <- streamDoneMsg{streamID: sid}
	}()

	return waitForStreamMsg(ch)
}

func (m *model) startGatewayPrompt(userText string) tea.Cmd {
	if len(m.messages) == 0 {
		m.messages = append(m.messages, gateway.Message{
			Role:    "system",
			Content: gateway.BuildSystemPrompt(),
		})
		if m.extraContext != "" {
			userText = userText + "\n\nAttached input context:\n```\n" + m.extraContext + "\n```"
			m.extraContext = ""
		}
	}
	if !m.noScrape {
		m.cancelActiveStream()
		m.streamID++
		sid := m.streamID
		m.scraping = true
		m.statusToast = "Fetching live data..."
		return func() tea.Msg {
			er := scraper.DefaultClient.EnrichPrompt(context.Background(), userText)
			return scrapeDoneMsg{
				streamID:    sid,
				userText:    userText,
				enrichedCtx: er.FormatContext(),
				sources:     er.Sources,
			}
		}
	}
	m.messages = append(m.messages, gateway.Message{Role: "user", Content: userText})
	return m.startGatewayTurn()
}

func (m *model) dispatchPendingQueries() tea.Cmd {
	if m.streaming {
		return nil
	}
	var cmds []tea.Cmd
	sid := m.streamID
	for _, q := range m.streamParser.LastResult.Queries {
		if q.Tool == "" || m.queryFetchedSig[q.ID] == q.ArgsSignature {
			continue
		}
		m.queryFetchedSig[q.ID] = q.ArgsSignature
		qCopy := q
		cmds = append(cmds, func() tea.Msg {
			res, err := scraper.DefaultClient.ExecuteTool(context.Background(), qCopy.Tool, qCopy.Args)
			return queryResultMsg{
				streamID: sid,
				queryID:  qCopy.ID,
				sig:      qCopy.ArgsSignature,
				result:   res,
				err:      err,
			}
		})
	}
	return tea.Batch(cmds...)
}

func (m *model) startGatewayTurn() tea.Cmd {
	m.resetParserForNewStream()
	sid := m.streamID
	ctx, cancel := context.WithCancel(context.Background())
	m.cancelStream = cancel
	ch := make(chan tea.Msg, 64)
	m.streamCh = ch
	msgsCopy := make([]gateway.Message, len(m.messages))
	copy(msgsCopy, m.messages)

	go func() {
		defer close(ch)
		err := m.gwClient.StreamChat(ctx, msgsCopy, func(delta string) {
			select {
			case <-ctx.Done():
			case ch <- streamDeltaMsg{streamID: sid, delta: delta}:
			}
		})
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			ch <- streamErrMsg{streamID: sid, err: err}
			return
		}
		ch <- streamDoneMsg{streamID: sid}
	}()

	return waitForStreamMsg(ch)
}

func (m *model) rerender() tea.Cmd {
	m.stateStore.SyncFromParse(m.streamParser.LastResult)

	m.renderCtx.Width = maxInt(40, m.width-6)
	m.renderCtx.State = m.streamParser.State
	m.renderCtx.FocusIndex = m.focusIdx
	m.renderCtx.FocusedID = ""
	m.renderCtx.ActiveID = m.activeFlashID
	m.renderCtx.ValidationErrors = m.validationErrors
	m.renderCtx.ImageCache = media.DefaultCache

	m.renderOut = renderer.Render(m.streamParser.LastResult, m.renderCtx)
	if len(m.renderOut.Focusables) == 0 {
		m.focusIdx = 0
	} else if m.focusIdx >= len(m.renderOut.Focusables) {
		m.focusIdx = len(m.renderOut.Focusables) - 1
	} else if m.focusIdx < 0 {
		m.focusIdx = 0
	}
	if m.renderCtx.FocusIndex != m.focusIdx {
		m.renderCtx.FocusIndex = m.focusIdx
		m.renderOut = renderer.Render(m.streamParser.LastResult, m.renderCtx)
	}

	m.syncViewportContent()

	if m.renderOut.DeclarativeModal != nil && m.renderOut.DeclarativeModal.Open && m.mode != modeModal {
		dm := *m.renderOut.DeclarativeModal
		dm.ReturnFocus = m.focusIdx
		m.stateStore.Modal = dm
		m.openModalOverlay()
	}

	if len(m.renderOut.PendingImages) == 0 {
		if _, hasKitty := media.DefaultCache.ActiveKittyPayloads(); hasKitty {
			return tea.Tick(360*time.Millisecond, func(time.Time) tea.Msg { return kittyFlushDoneMsg{} })
		}
		return nil
	}
	var cmds []tea.Cmd
	for _, p := range m.renderOut.PendingImages {
		cmds = append(cmds, media.DefaultCache.FetchCmd(p.URL, p.Cols, p.MaxRows))
	}
	if _, hasKitty := media.DefaultCache.ActiveKittyPayloads(); hasKitty {
		cmds = append(cmds, tea.Tick(360*time.Millisecond, func(time.Time) tea.Msg { return kittyFlushDoneMsg{} }))
	}
	return tea.Batch(cmds...)
}

func (m *model) syncViewportContent() {
	vpH := maxInt(6, m.height-3)
	m.vp.Width = maxInt(40, m.width)
	m.vp.Height = vpH

	var raw string
	switch {
	case m.errMsg != "":
		raw = renderer.StyleError.Width(maxInt(30, m.width-6)).Render(m.errMsg)
	case m.rawMode:
		raw = lipgloss.NewStyle().Foreground(renderer.ColorCode).Render(m.streamParser.Buffer())
	default:
		raw = m.renderOut.View
	}
	lines := strings.Split(raw, "\n")
	var padded strings.Builder
	for i, l := range lines {
		if i > 0 {
			padded.WriteByte('\n')
		}
		padded.WriteString("  ")
		padded.WriteString(l)
	}
	m.vp.SetContent(padded.String())
}

func (m *model) ensureFocusVisible() {
	if m.focusIdx < 0 || m.focusIdx >= len(m.renderOut.Focusables) {
		return
	}
	f := m.renderOut.Focusables[m.focusIdx]
	top := f.LineStart
	bot := f.LineEnd
	if top < m.vp.YOffset {
		m.vp.SetYOffset(maxInt(0, top-1))
	} else if bot >= m.vp.YOffset+m.vp.Height {
		m.vp.SetYOffset(bot - m.vp.Height + 2)
	}
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.promptInput.Width = maxInt(20, m.width-28)
		m.editInput.Width = maxInt(20, m.width-28)
		return m, m.rerender()

	case streamDeltaMsg:
		if msg.streamID == m.streamID {
			m.streamParser.Push(msg.delta)
			imgCmd := m.rerender()
			return m, tea.Batch(waitForStreamMsg(m.streamCh), imgCmd)
		}
		return m, nil

	case streamDoneMsg:
		if msg.streamID == m.streamID {
			m.streaming = false
			m.cancelStream = nil
			m.streamParser.Finish()
			if !m.demoMode && len(m.messages) > 0 {
				m.messages = append(m.messages, gateway.Message{
					Role:    "assistant",
					Content: m.streamParser.Buffer(),
				})
			}
			imgCmd := m.rerender()
			qCmd := m.dispatchPendingQueries()
			return m, tea.Batch(imgCmd, qCmd)
		}
		return m, nil

	case scrapeDoneMsg:
		if msg.streamID == m.streamID {
			m.scraping = false
			userMsg := msg.userText
			if msg.enrichedCtx != "" {
				userMsg += "\n\n" + msg.enrichedCtx
				m.statusToast = "✓ Live data: " + strings.Join(msg.sources, ", ")
			} else {
				m.statusToast = ""
			}
			m.messages = append(m.messages, gateway.Message{Role: "user", Content: userMsg})
			return m, m.startGatewayTurn()
		}
		return m, nil

	case queryResultMsg:
		if msg.streamID == m.streamID {
			if msg.err == nil && msg.result != nil {
				m.streamParser.QueryResults[msg.queryID] = msg.result
				m.streamParser.Reparse()
				m.statusToast = "✓ Loaded " + msg.queryID
				return m, m.rerender()
			}
			if msg.err != nil {
				m.statusToast = "⚠ Query " + msg.queryID + ": " + msg.err.Error()
			}
		}
		return m, nil

	case streamErrMsg:
		if msg.streamID == m.streamID {
			m.streaming = false
			m.cancelStream = nil
			m.errMsg = msg.err.Error()
			m.syncViewportContent()
		}
		return m, nil

	case media.ImageLoadedMsg:
		if msg.Err == nil {
			m.statusToast = "✓ Image loaded"
		}
		cmd := m.rerender()
		if media.SupportsKittyGraphics() {
			return m, tea.Batch(cmd, tea.Tick(360*time.Millisecond, func(time.Time) tea.Msg { return kittyFlushDoneMsg{} }))
		}
		return m, cmd

	case kittyFlushDoneMsg:
		// Triggers a clean View() pass after Kitty APC upload window expires.
		return m, nil

	case flashClearMsg:
		if msg.seq == m.flashSeq && m.activeFlashID != "" {
			m.activeFlashID = ""
			return m, m.rerender()
		}
		return m, nil

	case tea.MouseMsg:
		return m.handleMouse(msg)

	case tea.KeyMsg:
		switch m.mode {
		case modePrompt:
			return m.handlePromptKey(msg)
		case modeEditInput:
			return m.handleEditInputKey(msg)
		case modeSelectPicker:
			return m.handleSelectPickerKey(msg)
		case modeModal:
			return m.handleModalKey(msg)
		default:
			return m.handleNormalKey(msg)
		}
	}
	return m, nil
}

func (m *model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Action != tea.MouseActionPress {
		return m, nil
	}
	if msg.Button == tea.MouseButtonWheelUp {
		m.vp.LineUp(3)
		return m, nil
	}
	if msg.Button == tea.MouseButtonWheelDown {
		m.vp.LineDown(3)
		return m, nil
	}
	if msg.Button != tea.MouseButtonLeft || m.mode != modeNormal || m.rawMode || m.showHelp {
		return m, nil
	}

	const headerLines = 1
	const leftPad = 2
	targetLine := (msg.Y - headerLines) + m.vp.YOffset
	targetCol := msg.X - leftPad
	for i, f := range m.renderOut.Focusables {
		if targetLine >= f.LineStart && targetLine <= f.LineEnd && targetCol >= f.ColStart-1 && targetCol <= f.ColEnd+1 {
			m.focusIdx = i
			imgCmd := m.rerender()
			actCmd := m.activateFocused()
			return m, tea.Batch(imgCmd, actCmd)
		}
	}
	return m, nil
}

func (m *model) handlePromptKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		m.cancelActiveStream()
		return m, tea.Quit
	case "esc":
		m.mode = modeNormal
		m.promptInput.Blur()
		return m, nil
	case "enter":
		txt := strings.TrimSpace(m.promptInput.Value())
		m.promptInput.SetValue("")
		m.promptInput.Blur()
		m.mode = modeNormal
		if txt == "" {
			return m, nil
		}
		if strings.HasPrefix(txt, "/new ") {
			txt = strings.TrimSpace(strings.TrimPrefix(txt, "/new "))
			m.messages = nil
		} else if strings.Contains(txt, "http://") || strings.Contains(txt, "https://") {
			// Fresh context when inspecting an explicit URL so prior conversation topics don't bleed in.
			m.messages = nil
		}
		if txt == "" {
			return m, nil
		}
		m.demoMode = false
		return m, m.startGatewayPrompt(txt)
	}
	var cmd tea.Cmd
	m.promptInput, cmd = m.promptInput.Update(msg)
	return m, cmd
}

func (m *model) handleEditInputKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		m.cancelActiveStream()
		return m, tea.Quit
	case "esc":
		m.mode = modeNormal
		m.editInput.Blur()
		return m, nil
	case "enter":
		val := m.editInput.Value()
		m.editInput.Blur()
		m.mode = modeNormal
		imgCmd := m.setFieldValue(m.editTarget, val)
		return m, imgCmd
	}
	var cmd tea.Cmd
	m.editInput, cmd = m.editInput.Update(msg)
	return m, cmd
}

func (m *model) handleSelectPickerKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	opts := m.selectTarget.Options
	switch msg.String() {
	case "ctrl+c":
		m.cancelActiveStream()
		return m, tea.Quit
	case "esc", "q":
		m.mode = modeNormal
		return m, nil
	case "j", "down", "tab", "right":
		if len(opts) > 0 {
			m.selectCursor = (m.selectCursor + 1) % len(opts)
		}
	case "k", "up", "shift+tab", "left":
		if len(opts) > 0 {
			m.selectCursor = (m.selectCursor - 1 + len(opts)) % len(opts)
		}
	case "enter":
		var imgCmd tea.Cmd
		if m.selectCursor >= 0 && m.selectCursor < len(opts) {
			imgCmd = m.setFieldValue(m.selectTarget, opts[m.selectCursor].Value)
		}
		m.mode = modeNormal
		return m, imgCmd
	default:
		s := msg.String()
		if len(s) == 1 && s[0] >= '1' && s[0] <= '9' {
			idx := int(s[0] - '1')
			if idx < len(opts) {
				imgCmd := m.setFieldValue(m.selectTarget, opts[idx].Value)
				m.mode = modeNormal
				return m, imgCmd
			}
		}
	}
	return m, nil
}

func (m *model) handleModalKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		m.cancelActiveStream()
		return m, tea.Quit
	case "esc", "q":
		m.focusIdx = m.stateStore.CloseModal()
		m.mode = modeNormal
		return m, m.rerender()
	case "tab", "right", "l", "j", "down":
		if len(m.modalActions) > 0 {
			m.modalActionIdx = (m.modalActionIdx + 1) % len(m.modalActions)
		}
	case "shift+tab", "left", "h", "k", "up":
		if len(m.modalActions) > 0 {
			m.modalActionIdx = (m.modalActionIdx - 1 + len(m.modalActions)) % len(m.modalActions)
		}
	case "enter", " ":
		if m.modalActionIdx >= 0 && m.modalActionIdx < len(m.modalActions) {
			b := m.modalActions[m.modalActionIdx]
			switch b.kind {
			case "copy":
				copyToClipboard(b.arg)
				m.statusToast = "✓ Copied to clipboard"
			case "open_url":
				openURL(b.arg)
				m.statusToast = "↗ Opened " + b.arg
			default:
				m.focusIdx = m.stateStore.CloseModal()
				m.mode = modeNormal
				return m, m.rerender()
			}
		}
	}
	return m, nil
}

func (m *model) handleNormalKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.showHelp {
		switch msg.String() {
		case "esc", "?", "q":
			m.showHelp = false
			return m, nil
		}
	}

	switch msg.String() {
	case "q", "ctrl+c":
		m.cancelActiveStream()
		return m, tea.Quit
	case "esc":
		if m.streaming {
			m.cancelActiveStream()
			m.statusToast = "■ Stream stopped"
			return m, m.rerender()
		}
	case "?":
		m.showHelp = !m.showHelp
		return m, nil
	case "r":
		m.rawMode = !m.rawMode
		m.vp.SetYOffset(0)
		m.syncViewportContent()
		return m, nil
	case "/":
		m.mode = modePrompt
		m.promptInput.SetValue("")
		m.promptInput.Focus()
		return m, textinput.Blink
	case "ctrl+n":
		m.cancelActiveStream()
		m.messages = nil
		m.demoMode = false
		m.mode = modePrompt
		m.promptInput.SetValue("")
		m.promptInput.Focus()
		m.statusToast = "✦ New fresh session"
		return m, textinput.Blink
	case "tab", "j", "down":
		if len(m.renderOut.Focusables) > 0 && !m.rawMode {
			m.focusIdx = (m.focusIdx + 1) % len(m.renderOut.Focusables)
			imgCmd := m.rerender()
			m.ensureFocusVisible()
			return m, imgCmd
		}
		m.vp.LineDown(1)
		return m, nil
	case "shift+tab", "k", "up":
		if len(m.renderOut.Focusables) > 0 && !m.rawMode {
			m.focusIdx = (m.focusIdx - 1 + len(m.renderOut.Focusables)) % len(m.renderOut.Focusables)
			imgCmd := m.rerender()
			m.ensureFocusVisible()
			return m, imgCmd
		}
		m.vp.LineUp(1)
		return m, nil
	case "right", "l":
		if m.focusIdx >= 0 && m.focusIdx < len(m.renderOut.Focusables) && !m.rawMode {
			f := m.renderOut.Focusables[m.focusIdx]
			if f.Kind == "slider" {
				return m, m.stepSlider(f, 1)
			}
			m.moveFocusHorizontal(1)
			imgCmd := m.rerender()
			m.ensureFocusVisible()
			return m, imgCmd
		}
	case "left", "h":
		if m.focusIdx >= 0 && m.focusIdx < len(m.renderOut.Focusables) && !m.rawMode {
			f := m.renderOut.Focusables[m.focusIdx]
			if f.Kind == "slider" {
				return m, m.stepSlider(f, -1)
			}
			m.moveFocusHorizontal(-1)
			imgCmd := m.rerender()
			m.ensureFocusVisible()
			return m, imgCmd
		}
	case "ctrl+d", "pgdown":
		m.vp.HalfPageDown()
		return m, nil
	case "ctrl+u", "pgup":
		m.vp.HalfPageUp()
		return m, nil
	case "enter":
		return m, m.activateFocused()
	case " ":
		if m.focusIdx >= 0 && m.focusIdx < len(m.renderOut.Focusables) {
			f := m.renderOut.Focusables[m.focusIdx]
			if f.Kind == "checkbox" || f.Kind == "checkbox_group_item" || f.Kind == "radio_item" || f.Kind == "chip" || f.Kind == "select" || f.Kind == "accordion" || f.Kind == "tab" {
				return m, m.activateFocused()
			}
		}
	}
	return m, nil
}

func (m *model) moveFocusHorizontal(dir int) {
	if len(m.renderOut.Focusables) <= 1 {
		return
	}
	cur := m.renderOut.Focusables[m.focusIdx]
	bestIdx := -1
	bestScore := 1 << 30
	for i, f := range m.renderOut.Focusables {
		if i == m.focusIdx {
			continue
		}
		dx := f.ColStart - cur.ColStart
		if dir > 0 && dx <= 0 {
			continue
		}
		if dir < 0 && dx >= 0 {
			continue
		}
		dy := f.Line - cur.Line
		if dy < 0 {
			dy = -dy
		}
		if dy > 4 {
			continue
		}
		if dx < 0 {
			dx = -dx
		}
		score := dy*1000 + dx
		if score < bestScore {
			bestScore = score
			bestIdx = i
		}
	}
	if bestIdx >= 0 {
		m.focusIdx = bestIdx
	} else {
		m.focusIdx = (m.focusIdx + dir + len(m.renderOut.Focusables)) % len(m.renderOut.Focusables)
	}
}

func (m *model) stepSlider(f renderer.Focusable, dir float64) tea.Cmd {
	cur := 0.0
	if n, ok := f.Value.(float64); ok {
		cur = n
	}
	step := f.SliderStep
	if step <= 0 {
		step = 1
	}
	next := cur + dir*step
	if next < f.SliderMin {
		next = f.SliderMin
	}
	if next > f.SliderMax {
		next = f.SliderMax
	}
	m.statusToast = fmt.Sprintf("✓ %s → %g", f.Label, next)
	return m.setFieldValue(f, next)
}

func (m *model) setFieldValue(f renderer.Focusable, val any) tea.Cmd {
	if f.BindingVar != "" {
		m.streamParser.State[f.BindingVar] = val
		m.stateStore.SetVar(f.BindingVar, val)
	}
	fe := renderer.FieldEntry{
		Name:          f.Name,
		Value:         val,
		ComponentType: f.Kind,
		Rules:         f.Rules,
		BindingVar:    f.BindingVar,
	}
	if f.FormName != "" {
		if m.renderCtx.FormState[f.FormName] == nil {
			m.renderCtx.FormState[f.FormName] = make(map[string]renderer.FieldEntry)
		}
		m.renderCtx.FormState[f.FormName][f.Name] = fe
	} else {
		m.renderCtx.PageFields[f.Name] = fe
	}
	if len(f.Rules) > 0 {
		m.validationErrors[f.Name] = renderer.ValidateField(val, f.Rules)
	}
	m.streamParser.Reparse()
	imgCmd := m.rerender()
	qCmd := m.dispatchPendingQueries()
	return tea.Batch(imgCmd, qCmd)
}

func (m *model) validateForm(formName string) bool {
	m.validationErrors = make(map[string]string)
	if formName == "" {
		return true
	}
	fields, ok := m.renderCtx.FormState[formName]
	if !ok {
		return true
	}
	valid := true
	for name, fe := range fields {
		if errMsg := renderer.ValidateField(fe.Value, fe.Rules); errMsg != "" {
			m.validationErrors[name] = errMsg
			valid = false
		}
	}
	return valid
}

func (m *model) triggerButtonFlash(fid string) tea.Cmd {
	m.flashSeq++
	seq := m.flashSeq
	m.activeFlashID = fid
	return tea.Tick(180*time.Millisecond, func(time.Time) tea.Msg {
		return flashClearMsg{seq: seq}
	})
}

func (m *model) activateFocused() tea.Cmd {
	if m.focusIdx < 0 || m.focusIdx >= len(m.renderOut.Focusables) {
		return nil
	}
	f := m.renderOut.Focusables[m.focusIdx]
	switch f.Kind {
	case "button":
		if f.Disabled {
			return nil
		}
		if m.streaming {
			m.statusToast = "Wait for stream to finish before running actions."
			return nil
		}
		flashCmd := m.triggerButtonFlash(f.ID)
		actCmd := m.executeButtonAction(f)
		return tea.Batch(flashCmd, actCmd)

	case "tab":
		m.streamParser.State[f.StateKey] = f.TabValue
		m.streamParser.Reparse()
		m.statusToast = "Tab: " + f.Label
		return m.rerender()

	case "accordion":
		m.streamParser.State[f.StateKey] = !f.Checked
		m.streamParser.Reparse()
		return m.rerender()

	case "checkbox":
		return m.setFieldValue(f, !f.Checked)

	case "radio_item":
		m.statusToast = "✓ " + f.Label
		return m.setFieldValue(f, f.ItemName)

	case "chip":
		if f.ChipType == "single" {
			m.statusToast = "✓ Filter: " + f.Label
			return m.setFieldValue(f, f.ItemName)
		}
		var next []any
		if arr, ok := f.Value.([]any); ok {
			found := false
			for _, it := range arr {
				if fmt.Sprint(it) == f.ItemName {
					found = true
					continue
				}
				next = append(next, it)
			}
			if !found {
				next = append(next, f.ItemName)
			}
		} else {
			next = []any{f.ItemName}
		}
		return m.setFieldValue(f, next)

	case "checkbox_group_item":
		curMap := make(map[string]any)
		if f.BindingVar != "" {
			if existing, ok := m.streamParser.State[f.BindingVar].(map[string]any); ok {
				for k, v := range existing {
					curMap[k] = v
				}
			}
			curMap[f.ItemName] = !f.Checked
			m.streamParser.State[f.BindingVar] = curMap
		}
		m.streamParser.Reparse()
		return m.rerender()

	case "slider":
		return m.stepSlider(f, 1)

	case "input", "textarea":
		m.mode = modeEditInput
		m.editTarget = f
		m.editInput.Prompt = "✎ " + f.Label + ": "
		if f.Value != nil {
			m.editInput.SetValue(fmt.Sprint(f.Value))
		} else {
			m.editInput.SetValue("")
		}
		m.editInput.CursorEnd()
		m.editInput.Focus()
		return textinput.Blink

	case "select":
		if len(f.Options) == 0 {
			return nil
		}
		m.mode = modeSelectPicker
		m.selectTarget = f
		m.selectCursor = 0
		for i, o := range f.Options {
			if f.Value != nil && fmt.Sprint(f.Value) == o.Value {
				m.selectCursor = i
				break
			}
		}
	}
	return nil
}

func (m *model) executeButtonAction(f renderer.Focusable) tea.Cmd {
	var steps []parser.ActionStep
	if f.Action != nil && len(f.Action.Steps) > 0 {
		steps = f.Action.Steps
	} else {
		steps = []parser.ActionStep{{Type: "ToAssistant", Message: f.Label}}
	}

	needsValidation := false
	variant := f.Variant
	if variant == "" {
		variant = "primary"
	}
	if variant == "primary" && f.FormName != "" {
		for _, s := range steps {
			if s.Type == "ToAssistant" || s.Type == "Custom" || s.Type == "Run" {
				needsValidation = true
				break
			}
		}
	}
	if needsValidation && !m.validateForm(f.FormName) {
		m.statusToast = "✕ Please fix form validation errors"
		return m.rerender()
	}

	var cmds []tea.Cmd
	needsReparse := false

	for _, s := range steps {
		eff := m.stateStore.ApplyStep(s, f.FormName, m.focusIdx)
		if eff.Toast != "" {
			m.statusToast = eff.Toast
		}
		if eff.CopyText != "" {
			copyToClipboard(eff.CopyText)
		}
		if eff.OpenURL != "" {
			if strings.HasPrefix(eff.OpenURL, "http://") || strings.HasPrefix(eff.OpenURL, "https://") {
				openURL(eff.OpenURL)
				m.statusToast = "↗ Opened " + eff.OpenURL
			}
		}
		if eff.RunTarget != "" {
			delete(m.queryFetchedSig, eff.RunTarget)
			if qCmd := m.dispatchPendingQueries(); qCmd != nil {
				cmds = append(cmds, qCmd)
			}
		}
		if eff.NeedsReparse {
			needsReparse = true
		}
		if m.stateStore.Modal.Open {
			m.openModalOverlay()
			if m.stateStore.Modal.ImageURL != "" {
				if media.DefaultCache.MarkLoading(m.stateStore.Modal.ImageURL) {
					cmds = append(cmds, media.DefaultCache.FetchCmd(m.stateStore.Modal.ImageURL, 44, 14))
				}
			}
			if media.SupportsKittyGraphics() {
				cmds = append(cmds, tea.Tick(360*time.Millisecond, func(time.Time) tea.Msg { return kittyFlushDoneMsg{} }))
			}
		}
		if eff.AssistantMsg != "" {
			if needsReparse {
				m.streamParser.Reparse()
			}
			fs := m.stateStore.BuildFormState(f.FormName)
			if m.demoMode || eff.AssistantMsg == "demo" {
				m.demoMode = true
				prog := demoProgramForAction(eff.AssistantCtx, fs)
				return m.startDemoStream(prog)
			}
			turn := eff.AssistantMsg
			meta := map[string]any{}
			if eff.AssistantCtx != nil {
				meta["context"] = eff.AssistantCtx
			}
			if len(fs) > 0 {
				meta["formState"] = fs
			}
			if len(meta) > 0 {
				b, _ := json.Marshal(meta)
				turn += "\ncontext and form values = " + string(b)
			}
			return m.startGatewayPrompt(turn)
		}
		if s.Type == "Custom" && s.Name != "" {
			m.statusToast = "⚡ Action: @" + s.Name
		}
	}

	if needsReparse {
		m.streamParser.Reparse()
		if cmd := m.rerender(); cmd != nil {
			cmds = append(cmds, cmd)
		}
		if qCmd := m.dispatchPendingQueries(); qCmd != nil {
			cmds = append(cmds, qCmd)
		}
	}
	return tea.Batch(cmds...)
}

func (m *model) openModalOverlay() {
	m.mode = modeModal
	m.modalActionIdx = 0
	m.modalActions = []modalBtn{{label: "Close [Esc]", kind: "close"}}
	if u := m.stateStore.Modal.OpenURL; u != "" {
		m.modalActions = append(m.modalActions,
			modalBtn{label: "Open Page", kind: "open_url", arg: u},
			modalBtn{label: "Copy Link", kind: "copy", arg: u},
		)
	}
	if imgU := m.stateStore.Modal.ImageURL; imgU != "" {
		m.modalActions = append(m.modalActions, modalBtn{
			label: "Copy Image URL",
			kind:  "copy",
			arg:   imgU,
		})
	}
}

func copyToClipboard(text string) {
	// OSC 52 universal terminal clipboard sequence
	b64 := base64.StdEncoding.EncodeToString([]byte(text))
	_, _ = fmt.Fprintf(os.Stdout, "\x1b]52;c;%s\x07", b64)

	// Best-effort OS clipboard helper
	go func(s string) {
		var cmd *exec.Cmd
		switch runtime.GOOS {
		case "darwin":
			cmd = exec.Command("pbcopy")
		case "windows":
			cmd = exec.Command("clip")
		default:
			if _, err := exec.LookPath("wl-copy"); err == nil {
				cmd = exec.Command("wl-copy")
			} else if _, err := exec.LookPath("xclip"); err == nil {
				cmd = exec.Command("xclip", "-selection", "clipboard")
			} else if _, err := exec.LookPath("xsel"); err == nil {
				cmd = exec.Command("xsel", "--clipboard", "--input")
			}
		}
		if cmd != nil {
			cmd.Stdin = strings.NewReader(s)
			_ = cmd.Run()
		}
	}(text)
}

func openURL(u string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", u)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	_ = cmd.Start()
}

func renderSurfaceBar(width int, left, right string) string {
	if width < 10 {
		width = 10
	}
	lw := runewidth.StringWidth(ansi.Strip(left))
	rw := runewidth.StringWidth(ansi.Strip(right))
	padStyle := lipgloss.NewStyle().Background(renderer.ColorSurface).Foreground(renderer.ColorMuted)
	if right == "" {
		gap := maxInt(0, width-lw-2)
		return padStyle.Render(" ") + left + padStyle.Render(strings.Repeat(" ", gap)+" ")
	}
	gap := maxInt(1, width-lw-rw-2)
	return padStyle.Render(" ") + left + padStyle.Render(strings.Repeat(" ", gap)) + right + padStyle.Render(" ")
}

func (m *model) View() string {
	modeLabel := m.gwClient.Model
	if m.demoMode {
		modeLabel = "offline-demo"
	}
	status := lipgloss.NewStyle().Background(renderer.ColorSurface).Foreground(renderer.ColorSuccess).Render("✓ Ready")
	if m.scraping {
		status = lipgloss.NewStyle().Background(renderer.ColorSurface).Foreground(renderer.ColorCyan).Bold(true).Render("● Fetching live data...")
	} else if m.streaming {
		status = lipgloss.NewStyle().Background(renderer.ColorSurface).Foreground(renderer.ColorWarning).Bold(true).Render("● Streaming... [Esc stop]")
	}
	if m.errMsg != "" {
		status = lipgloss.NewStyle().Background(renderer.ColorSurface).Foreground(renderer.ColorDanger).Bold(true).Render("✕ Error")
	}
	surfSep := lipgloss.NewStyle().Background(renderer.ColorSurface).Foreground(renderer.ColorMuted).Render("  ")
	rawTag := ""
	if m.rawMode {
		rawTag = surfSep + renderer.StyleBadgeWarning.Render("RAW")
	}
	scrollTag := ""
	if m.vp.TotalLineCount() > m.vp.Height {
		arrow := "↕"
		if m.vp.AtTop() {
			arrow = "↓"
		} else if m.vp.AtBottom() {
			arrow = "↑"
		}
		scrollTag = lipgloss.NewStyle().Background(renderer.ColorSurface).Foreground(renderer.ColorMuted).
			Render(fmt.Sprintf("%s %d%%", arrow, int(m.vp.ScrollPercent()*100)))
	}
	leftHeader := renderer.StyleBadgeInfo.Render("openui-go") + surfSep +
		lipgloss.NewStyle().Background(renderer.ColorSurface).Foreground(renderer.ColorMuted).Render(modeLabel) +
		surfSep + status + rawTag
	kittyUploads, _ := media.DefaultCache.ActiveKittyPayloads()
	header := kittyUploads + renderSurfaceBar(m.width, leftHeader, scrollTag)

	var body string
	if m.showHelp {
		body = m.renderHelpOverlay()
	} else if m.mode == modeModal && m.stateStore.Modal.Open {
		body = m.renderModalOverlay()
	} else {
		body = m.vp.View()
	}

	var footer string
	switch m.mode {
	case modePrompt:
		left := lipgloss.NewStyle().Background(renderer.ColorSurface).Foreground(renderer.ColorAccentHi).Render(m.promptInput.View())
		right := lipgloss.NewStyle().Background(renderer.ColorSurface).Foreground(renderer.ColorMuted).Render("[Enter] Send  [/new ...] Fresh  [Esc] Cancel")
		footer = renderSurfaceBar(m.width, left, right)
	case modeEditInput:
		left := lipgloss.NewStyle().Background(renderer.ColorSurface).Foreground(renderer.ColorAccentHi).Render(m.editInput.View())
		right := lipgloss.NewStyle().Background(renderer.ColorSurface).Foreground(renderer.ColorMuted).Render("[Enter] Apply  [Esc] Cancel")
		footer = renderSurfaceBar(m.width, left, right)
	case modeSelectPicker:
		var opts []string
		for i, o := range m.selectTarget.Options {
			lbl := fmt.Sprintf("[%d] %s", i+1, o.Label)
			if i == m.selectCursor {
				opts = append(opts, renderer.StyleFocus.Render(lbl))
			} else {
				opts = append(opts, lipgloss.NewStyle().Background(renderer.ColorSurface).Foreground(renderer.ColorMuted).Render(lbl))
			}
		}
		lbl := lipgloss.NewStyle().Background(renderer.ColorSurface).Foreground(renderer.ColorAccent).Bold(true).Render("▾ " + m.selectTarget.Label + ": ")
		footer = renderSurfaceBar(m.width, lbl+strings.Join(opts, lipgloss.NewStyle().Background(renderer.ColorSurface).Render(" ")), "")
	case modeModal:
		left := lipgloss.NewStyle().Background(renderer.ColorSurface).Foreground(renderer.ColorMuted).Render("[Tab/h/l] Select Action  [Enter] Trigger  [Esc] Close Modal")
		footer = renderSurfaceBar(m.width, left, "")
	default:
		hint := lipgloss.NewStyle().Background(renderer.ColorSurface).Foreground(renderer.ColorMuted).
			Render("[Tab/j/k/h/l] Focus  [Enter/Click] Activate  [/] Prompt  [r] Raw  [?] Help  [q] Quit")
		if m.statusToast != "" {
			hint = renderer.StyleBadgeSuccess.Render(m.statusToast) + surfSep + hint
		}
		footer = renderSurfaceBar(m.width, hint, "")
	}

	return lipgloss.JoinVertical(lipgloss.Left, header, body, footer)
}

func (m *model) renderModalOverlay() string {
	modal := m.stateStore.Modal
	boxW := maxInt(38, minInt(82, m.width-8))
	innerW := boxW - 6

	var parts []string
	parts = append(parts, renderer.StyleHeader.Width(innerW).Render("✦ "+modal.Title))
	if modal.Subtitle != "" {
		parts = append(parts, renderer.StyleSubtitle.Width(innerW).Render(modal.Subtitle))
	}
	if modal.ImageURL != "" {
		imgStr, _ := media.DefaultCache.RenderCached(modal.ImageURL, modal.ImageAlt, minInt(44, innerW), 14)
		parts = append(parts, imgStr)
	}
	if modal.Description != "" {
		parts = append(parts, renderer.StyleText.Width(innerW).Render(modal.Description))
	}
	if len(modal.BodyNodes) > 0 {
		bodyRes := parser.ParseResult{
			Root:  &parser.Node{Type: "Stack", Args: []any{modal.BodyNodes, "column", "m"}},
			State: m.streamParser.State,
		}
		bodyOut := renderer.Render(bodyRes, &renderer.RenderContext{
			Width:      innerW,
			State:      m.streamParser.State,
			ImageCache: media.DefaultCache,
		})
		if bodyOut.View != "" {
			parts = append(parts, bodyOut.View)
		}
	}
	if len(modal.Meta) > 0 {
		sort.Slice(modal.Meta, func(i, j int) bool { return modal.Meta[i].Key < modal.Meta[j].Key })
		var metaLines []string
		for _, item := range modal.Meta {
			metaLines = append(metaLines, renderer.StyleMuted.Render(item.Key+": ")+renderer.StyleStatVal.Render(item.Value))
		}
		parts = append(parts, strings.Join(metaLines, "\n"))
	}

	var btns []string
	for i, b := range m.modalActions {
		st := lipgloss.NewStyle().
			Foreground(renderer.ColorAccent).
			Border(lipgloss.RoundedBorder()).
			BorderForeground(renderer.ColorBorder).
			Padding(0, 1)
		if i == m.modalActionIdx {
			st = lipgloss.NewStyle().
				Foreground(renderer.ColorAccentHi).
				Border(lipgloss.RoundedBorder()).
				BorderForeground(renderer.ColorAccentHi).
				Bold(true).
				Padding(0, 1)
		}
		if i > 0 {
			btns = append(btns, "  ")
		}
		btns = append(btns, st.Render("▸ "+b.label))
	}
	parts = append(parts, lipgloss.JoinHorizontal(lipgloss.Center, btns...))

	card := renderer.StyleModalBox.Width(boxW).Render(strings.Join(parts, "\n\n"))
	return lipgloss.Place(m.width, maxInt(6, m.height-3), lipgloss.Center, lipgloss.Center, card)
}

func (m *model) renderHelpOverlay() string {
	lines := []string{
		renderer.StyleHeader.Render("openui-go — Controls & Features"),
		"",
		renderer.StyleBold.Render("Navigation & Interaction"),
		"  Tab / j / Down     Next interactive widget",
		"  Shift+Tab / k / Up Previous interactive widget",
		"  h / l / Left/Right Spatial focus (or step Slider)",
		"  Enter / Space      Activate Button, Chip, Checkbox, Tab, Accordion, Select",
		"  Mouse Click        Direct hitbox activation + wheel scrolling",
		"",
		renderer.StyleBold.Render("Streaming & Prompts"),
		"  /                  Open live prompt bar (Bubble Tea textinput)",
		"  Esc                Stop active stream / close modal / cancel input",
		"  r                  Toggle raw OpenUI Lang source stream",
		"  q / Ctrl+C         Quit",
		"",
		renderer.StyleMuted.Render("Press Esc or ? to return."),
	}
	box := renderer.StyleModalBox.Width(minInt(74, maxInt(40, m.width-8))).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(m.width, maxInt(6, m.height-3), lipgloss.Center, lipgloss.Center, box)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func readPipedAndFileContext(filePath string) string {
	var parts []string
	if stat, err := os.Stdin.Stat(); err == nil && (stat.Mode()&os.ModeCharDevice) == 0 {
		data, err := io.ReadAll(io.LimitReader(os.Stdin, 64*1024))
		if err == nil {
			txt := strings.TrimSpace(string(data))
			if txt != "" {
				parts = append(parts, txt)
			}
		}
	}
	if strings.TrimSpace(filePath) != "" {
		if data, err := os.ReadFile(filePath); err == nil {
			if len(data) > 64*1024 {
				data = data[:64*1024]
			}
			parts = append(parts, string(data))
		}
	}
	return strings.Join(parts, "\n\n")
}

func main() {
	demoFlag := flag.Bool("demo", false, "Launch offline live System, RAM, Storage & Diagnostics demo")
	modelFlag := flag.String("model", gateway.DefaultModel, "OpenUI Gateway model ID")
	fileFlag := flag.String("file", "", "Optional file path to attach as context")
	allowExecFlag := flag.Bool("allow-exec", false, "Allow optional local utility actions")
	noScrapeFlag := flag.Bool("no-scrape", false, "Disable automatic live Open-API/URL scraping enrichment")
	flag.Parse()

	pipedCtx := readPipedAndFileContext(*fileFlag)

	args := flag.Args()
	demoMode := *demoFlag
	initialPrompt := ""
	if len(args) > 0 {
		if args[0] == "demo" {
			demoMode = true
		} else if !demoMode {
			initialPrompt = strings.Join(args, " ")
		}
	}

	var opts []tea.ProgramOption
	opts = append(opts, tea.WithAltScreen(), tea.WithMouseCellMotion())
	// If stdin was piped, re-attach /dev/tty so interactive TUI keyboard/mouse still works.
	if stat, err := os.Stdin.Stat(); err == nil && (stat.Mode()&os.ModeCharDevice) == 0 {
		if tty, err := os.Open("/dev/tty"); err == nil {
			defer tty.Close()
			opts = append(opts, tea.WithInput(tty))
		}
	}

	p := tea.NewProgram(
		newModel(demoMode, *allowExecFlag, *noScrapeFlag, initialPrompt, *modelFlag, pipedCtx),
		opts...,
	)
	_, err := p.Run()
	if media.SupportsKittyGraphics() {
		_, _ = os.Stdout.WriteString(media.KittyCleanupSequence())
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "openui-go error: %v\n", err)
		os.Exit(1)
	}
}
