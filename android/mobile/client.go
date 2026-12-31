//go:build android && pingrunner

package mobile

import (
	"encoding/json"
	"github.com/sagernet/sing-box/experimental/libbox"
	"pingrunner/engine"
	"pingrunner/updates"
)

// Client is owned by the application, not by a single activity or WebView.
type Client struct {
	core *engine.Client
}

func NewClient() *Client { return &Client{core: engine.New(true)} }

func (c *Client) Request(request string) string { return c.core.Request(request) }

func (c *Client) Start(platform libbox.PlatformInterface) string {
	return c.core.StartMobile(libbox.PingrunnerContext(platform), func(fd int) error {
		return platform.AutoDetectInterfaceControl(int32(fd))
	})
}

func (c *Client) Stop() string { return c.core.Request(`{"version":1,"op":"stop"}`) }

func (c *Client) Shade() string { return c.core.Shade() }

// Only native actions can use these bindings. No identity or login link is
// serialized into the request/reply channel shared with the popup.
type NodeVault interface {
	StoreNode(data []byte) error
}

func (c *Client) Join(dir string, data []byte, vault NodeVault) error {
	return c.core.Join(dir, data, vault.StoreNode)
}

func (c *Client) Leave() { c.core.Leave() }

func (c *Client) SignIn() string { return c.core.LoginURL() }

func (c *Client) Devices() (string, error) { return c.core.Devices() }

func (c *Client) Share(self, peer string, port int32) error {
	return c.core.Share(self, peer, int(port))
}

// Update functions are invoked by the native host, never by arbitrary WebView URLs.
func CheckUpdate(current string) (string, error) {
	result, err := updates.Check("android", current)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(result)
	return string(b), err
}

type UpdateListener interface {
	Progress(message string)
}

func DownloadUpdate(current, tag, digest, dir string, listener UpdateListener) (string, error) {
	result, err := updates.Download("android", current, tag, digest, dir, listener.Progress)
	if err != nil {
		b, err := json.Marshal(map[string]string{"error": err.Error()})
		return string(b), err
	}
	b, err := json.Marshal(result)
	return string(b), err
}
