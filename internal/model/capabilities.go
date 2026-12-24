package model

import (
	"fmt"

	"github.com/shenghongio/kraken-llm/internal/config"
)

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
	ParamTemperature       = "temperature"
	ParamMaxTokens         = "max_tokens"
	ParamTopP              = "top_p"
	ParamTopK              = "top_k"
	ParamServiceTier       = "service_tier"
	ParamReasoningEffort   = "reasoning_effort"
	ParamThinking          = "thinking"
)

// ParamSpec 描述单个参数在某个精确模型版本上的完整能力：
// 是否支持、允许的取值集合、默认值。
// Values 为 nil 表示不约束取值（任意值放行）；Default 为空表示未知。

// TODO: 当前参数校验在 service 层处理，尚未透传到 cli 层；后续随版本演进可能需要重新评估。

type ParamSpec struct {
	State   Capability
	Values  []string
	Default string
}

// Capabilities 描述一个精确模型版本（按 API Model ID 键控）的能力，
// 键为请求参数名，值为三态支持程度。
// 后续要扩展「允许值 / 默认值 / 约束」时，只在这里追加字段，
type Capabilities struct {
	Params map[string]ParamSpec
}

// Supported 查询某个参数的支持程度，，未登记时一律返回unknown，
// nil接收者安全，切不panic
func (c *Capabilities) Supported(param string) Capability {
	if c == nil || c.Params == nil {
		return CapUnknown
	}
	if v, ok := c.Params[param]; ok {
		return v.State
	}
	return CapUnknown
}

// Allowed 返回参数允许的取值集合；nil 表示不约束
func (c *Capabilities) Allowed(param string) []string {
	if c == nil || c.Params == nil {
		return nil
	}
	return c.Params[param].Values
}

// Validate 校验一个参数值：
//   - unsupported → 报错
//   - 有 Values 约束且值不在集合内 → 报错（对应上游 400 的前置拦截）
//   - unknown / 无约束 / 空值 → 放行
func (c *Capabilities) Validate(param, value string) error {
	switch c.Supported(param) {
	case CapUnsupported:
		return fmt.Errorf("parameter %s is not supported", param)
	case CapUnknown, CapSupported:
	}
	if value == "" {
		return nil
	}
	if allowed := c.Allowed(param); len(allowed) > 0 {
		for _, a := range allowed {
			if a == value {
				return nil
			}
		}
		return fmt.Errorf("parameter %q: value %q not allowed (allowed: %v)", param, value, allowed)
	}
	return nil
}

// registry 是哪只能止注册表，键为精确 API Model ID（不是别名）
var registry = map[string]*Capabilities{}

// ParseCapability 把 YAML 里的三态字符串转成枚举。
// 非法值返回错误，而不是静默当作 unknown——拼错的 unsupported 若被当成
// unknown 会静默放行，破坏「未知不得静默当作支持」这条底线。
func ParseCapability(s string) (Capability, error) {
	switch s {
	case "supported":
		return CapSupported, nil
	case "unsupported":
		return CapUnsupported, nil
	case "unknown":
		return CapUnknown, nil
	default:
		return CapUnknown, fmt.Errorf("invalid capability %q (want supported/unsupported/unknown)", s)
	}
}

// LoadCapabilities 把 config.yaml 的能力段加载进注册表。
// 语义约定：state 显式给三态；state 缺省但声明了 values 即视为 supported；
// 两者都没有为 unknown。
// 任一条非法即整体返回错误，不让半成品注册表生效。
// 注意：registry 是包级全局，本函数只应在每次进程启动后调用一次。
func LoadCapabilities(rew map[string]map[string]config.ParamSpecConfig) error {
	for modelID, params := range rew {
		caps := &Capabilities{Params: map[string]ParamSpec{}}
		for k, pc := range params {
			state := CapUnknown
			if pc.State != "" {
				s, err := ParseCapability(pc.State)
				if err != nil {
					return fmt.Errorf("capabilities[%q][%q]: %w", modelID, k, err)
				}
				state = s
			} else if len(pc.Value) > 0 {
				state = CapSupported
			}
			caps.Params[k] = ParamSpec{State: state, Values: pc.Value, Default: pc.Default}
		}
		registry[modelID] = caps
	}
	return nil
}

// Lookup 按精确api model id 查询能力：未命中返回nil,
// 调用方应该把nil 作为全部nuknown
func Lookup(modelID string) *Capabilities {
	return registry[modelID]
}
