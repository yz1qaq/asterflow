// 用于桌面联调的本地 MCP 服务，只提供一条固定的示例订单。
package main

import (
	"context"
	"log"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func main() {
	srv := server.NewMCPServer("asterflow-order-fixture", "1.0", server.WithToolCapabilities(false))
	orderTool := mcp.NewTool("get_order",
		mcp.WithDescription("按订单号查询示例订单"),
		mcp.WithString("order_id", mcp.Required(), mcp.Description("示例订单号 MCP-1001")),
	)
	srv.AddTool(orderTool, getOrder)

	// 让 SDK 处理初始化、工具发现和调用，只在本机提供试跑端点。
	const addr = "127.0.0.1:8092"
	transport := server.NewStreamableHTTPServer(srv, server.WithEndpointPath("/mcp"))
	log.Printf("示例订单 MCP 服务监听 http://%s/mcp", addr)
	if err := transport.Start(addr); err != nil {
		log.Fatal(err)
	}
}

func getOrder(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	id, err := req.RequireString("order_id")
	if err != nil {
		return mcp.NewToolResultError("需要字符串类型的 order_id"), nil
	}
	if id != "MCP-1001" {
		return mcp.NewToolResultError("查无此订单"), nil
	}
	return mcp.NewToolResultText("订单 MCP-1001 已发货"), nil
}
