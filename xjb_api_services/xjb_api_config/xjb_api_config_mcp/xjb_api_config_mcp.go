package xjb_api_config_mcp

var (
	CurrentAPICfgMCP *XJBAPIConfigMCP
)

type XJBAPIConfigMCPTransportType string

const (
	MCPTransportTypeStdio          XJBAPIConfigMCPTransportType = "stdio"           // local process via stdin/stdout
	MCPTransportTypeSSE            XJBAPIConfigMCPTransportType = "sse"             // HTTP + Server-Sent Events
	MCPTransportTypeStreamableHTTP XJBAPIConfigMCPTransportType = "streamable-http" // Streamable HTTP (preferred)
)

type XJBAPIConfigMCP struct {
	Enabled bool `yaml:"enabled" json:"enabled" toml:"enabled"`
	// BindAddress 是监听地址（必填，无缺省）：127.0.0.1 仅本机，0.0.0.0 全部网卡。
	BindAddress      string                       `yaml:"bind_address" json:"bind_address" toml:"bind_address" comment:"监听地址（必填）：127.0.0.1 仅本机；0.0.0.0 对外"`
	Port             int                          `yaml:"port" json:"port" toml:"port"`
	MCPTransportType XJBAPIConfigMCPTransportType `yaml:"mcp_transport_type" json:"mcp_transport_type" toml:"mcp_transport_type"`
}
