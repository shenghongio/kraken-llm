package model

import (
	"fmt"

	"github.com/shenghongio/kraken-llm/internal/config"
)

// Model 是运行期使用的模型视图，独立于配置结构。
// 默认模型唯一来源是配置顶层 default_model，此处不携带任何默认标记，
// 避免出现「配置强制指定」与「列表取第一个」两套语义。
// V0.4 起 Name 与 ModelID 分离：
//   - Name         用户别名（-m 指定、models 命令展示）
//   - ModelID      实际 API Model ID（newProvider 传给 Provider，Provider 层无感知）
//   - Capabilities 能力引用键，供请求参数校验查表
type Model struct {
	Name         string
	ModelID      string
	Capabilities string
	Provider     string
	Temperature  *float64
	MaxTokens    *int
	TopP         *float64 // 核采样，跨厂商
	TopK         *int     // 仅 Gemini，OpenAI 忽略
	Params       map[string]string
}

// FromConfig 把配置层的模型声明转换为运行期模型列表。
// Model 留空时回退到 Name、Capabilities 留空时回退到 ModelID，
// 保证旧配置（只写 name + provider）行为完全不变
func FromConfig(models []config.ModelConfig) []Model {
	out := make([]Model, 0, len(models))
	for _, m := range models {
		modelID := m.Model
		if modelID == "" {
			modelID = m.Name
		}
		capRef := m.Capabilities
		if capRef == "" {
			capRef = modelID
		}
		out = append(out, Model{
			Name:         m.Name,
			ModelID:      modelID,
			Capabilities: capRef,
			Provider:     m.Provider,
			Temperature:  m.Temperature,
			MaxTokens:    m.MaxTokens,
			TopP:         m.TopP,
			TopK:         m.TopK,
			Params:       m.Params,
		})
	}
	return out
}

// Resolve 按名称查找模型。名称唯一性由 config.Validate 保证，
// 这里只需返回第一个命中项。
func Resolve(name string, models []Model) (*Model, error) {
	for i := range models {
		if models[i].Name == name {
			return &models[i], nil
		}
	}
	return nil, fmt.Errorf("config: model %s not found", name)
}
