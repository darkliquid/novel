package studio

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"golang.design/x/clipboard"
)

const clipboardTimeout = 2 * time.Second

// ClipboardProvider abstracts clipboard writes (OS + OSC 52) and reads so studio
// remains pure-Go, works over headless/SSH sessions, and can be isolated in tests.
type ClipboardProvider interface {
	Copy(text string) tea.Cmd
	Read() (string, error)
}

type hybridClipboard struct {
	mu       sync.Mutex
	register string
	writeOS  func(string) error
	readOS   func() (string, error)
}

func newHybridClipboard() *hybridClipboard {
	return &hybridClipboard{
		writeOS: writeSystemClipboard,
		readOS:  readSystemClipboard,
	}
}

func writeSystemClipboard(text string) error {
	if err := clipboard.Init(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), clipboardTimeout)
	defer cancel()
	_, err := clipboard.Write(ctx, clipboard.FmtText, []byte(text))
	return err
}

func readSystemClipboard() (string, error) {
	if err := clipboard.Init(); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), clipboardTimeout)
	defer cancel()
	data, err := clipboard.Read(ctx, clipboard.FmtText)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (c *hybridClipboard) Copy(text string) tea.Cmd {
	clean := sanitizeClipboardText(text)
	c.mu.Lock()
	c.register = clean
	writeFn := c.writeOS
	c.mu.Unlock()

	if writeFn != nil {
		_ = writeFn(clean)
	}
	return tea.SetClipboard(clean)
}

func (c *hybridClipboard) Read() (string, error) {
	c.mu.Lock()
	readFn := c.readOS
	reg := c.register
	c.mu.Unlock()

	if readFn != nil {
		if text, err := readFn(); err == nil {
			clean := sanitizeClipboardText(text)
			if clean != "" {
				return clean, nil
			}
		}
	}
	if reg != "" {
		return reg, nil
	}
	return "", errors.New("clipboard is empty")
}

type memoryClipboard struct {
	mu         sync.Mutex
	text       string
	copyCalls  int
	lastCopied string
	readErr    error
}

func newMemoryClipboard() *memoryClipboard {
	return &memoryClipboard{}
}

func (c *memoryClipboard) Copy(text string) tea.Cmd {
	clean := sanitizeClipboardText(text)
	c.mu.Lock()
	c.text = clean
	c.lastCopied = clean
	c.copyCalls++
	c.mu.Unlock()
	return tea.SetClipboard(clean)
}

func (c *memoryClipboard) Read() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.readErr != nil {
		return "", c.readErr
	}
	return c.text, nil
}

func (c *memoryClipboard) SetText(text string) {
	clean := sanitizeClipboardText(text)
	c.mu.Lock()
	c.text = clean
	c.mu.Unlock()
}

func sanitizeClipboardText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}
