package gateway

import (
	"context"
	"net/http"

	"github.com/DamonZS/Jianmu/internal/provider"
)

// signTopo is Provider.SignTopo, replaced in tests that have no device
// credential. It signs a device-bound TopoReduce provider's request just
// before it goes on the wire, and is a no-op for every other provider.
var signTopo = func(ctx context.Context, p provider.Provider, req *http.Request) error {
	return p.SignTopo(ctx, req)
}
