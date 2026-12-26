package restapi

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// mcpReadingTools are the tools served while server.media_mcp_writes is off: a
// call changes nothing, in Streamline or in anything it talks to. Any tool
// missing here counts as writing, so a new one stays closed until it is added.
//
// ReadOnlyHint does not decide this. It is a hint to the client, and the
// release searches carry it although each stores choices only a start tool can
// use and spends a search on every indexer.
var mcpReadingTools = map[string]bool{
	"search_movie_titles":  true,
	"search_series_titles": true,
	"get_series_details":   true,
	"download_queue":       true,
	"download_status":      true,
}

// mcpReadingOnly narrows a server to mcpReadingTools: it leaves the others out
// of the list and refuses a call to one before its arguments are looked at.
func mcpReadingOnly(next mcp.MethodHandler) mcp.MethodHandler {
	return func(
		ctx context.Context,
		method string,
		req mcp.Request,
	) (mcp.Result, error) {
		if method == "tools/call" {
			var name string
			if call, ok := req.(*mcp.CallToolRequest); ok && call.Params != nil {
				name = call.Params.Name
			}
			if !mcpReadingTools[name] {
				var refused mcp.CallToolResult
				refused.SetError(fmt.Errorf(
					"%q is not available: this server only serves tools that "+
						"read. An administrator can allow the others by setting "+
						"server.media_mcp_writes to true and restarting Streamline",
					name,
				))
				return &refused, nil
			}
		}
		result, err := next(ctx, method, req)
		if list, ok := result.(*mcp.ListToolsResult); ok && list != nil {
			reading := make([]*mcp.Tool, 0, len(list.Tools))
			for _, tool := range list.Tools {
				if mcpReadingTools[tool.Name] {
					reading = append(reading, tool)
				}
			}
			list.Tools = reading
		}
		return result, err
	}
}
