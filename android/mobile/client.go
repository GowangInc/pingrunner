//go:build android && pingrunner

package mobile

import (
	"github.com/sagernet/sing-box/experimental/libbox"
	"pingrunner/engine"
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
