//go:build android && pingrunner

// Compiled in the private copy of the pinned libbox package. Reuse its TUN
// descriptor duplication, owner lookup and default network monitor directly,
// without starting libbox's external command server.
package libbox

import (
	"context"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/service/powerreport"
	"github.com/sagernet/sing/service"
)

func PingrunnerContext(platform PlatformInterface) context.Context {
	manager := powerreport.NewManager()
	ctx := service.ContextWith(baseContext(platform), manager)
	return service.ContextWith[adapter.PlatformInterface](ctx, &platformInterfaceWrapper{iif: platform, powerManager: manager})
}
