package model

// Capability 是单个请求参数在某个具体模型上的支持程度
type Capability string

const (
	CapSupported   Capability = "supported"
	CapUnsupported Capability = "unsupported"
	CapUnknown     Capability = "unknown"
)

// 请求参数名常量：能力注册表与请求校验统一使用这些键，
// 避免魔法字符串散落在 CLI 层。后续新增可校验的参数时在这里追加。
const (
	ParamSystemInstruction = "system_instruction"
	ParamStream            = "stream"
)

// Capabilities 描述一个精确模型版本（按 API Model ID 键控）的能力，
// 键为请求参数名，值为三态支持程度。
// 后续要扩展「允许值 / 默认值 / 约束」时，只在这里追加字段，
type Capabilities struct {
	Params map[string]Capability
}

// Supported 查询某个参数的支持程度，，未登记时一律返回unknown，
// nil接收者安全，切不panic
func (c *Capabilities) Supported(param string) Capability {
	if c == nil || c.Params == nil {
		return CapUnknown
	}
	if v, ok := c.Params[param]; ok {
		return v
	}
	return CapUnknown
}

// registry 是哪只能止注册表，键为精确 API Model ID（不是别名）
var registry = map[string]*Capabilities{
	// "gemini-2.5-flash": {Params: map[string]Capability{
	// 	"temperature": CapSupported,
	// }},

}

// Lookup 按精确api model id 查询能力：未命中返回nil,
// 调用方应该把nil 作为全部nuknown
func Lookup(modelID string) *Capabilities {
	return registry[modelID]
}
