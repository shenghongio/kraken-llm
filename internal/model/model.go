package model

import "github.com/shenghongio/kraken-llm/internal/config"

type Model struct {
	Name     string
	Provider string
	Default  bool
}

func FromConfig(models []config.ModelConfig) []Model {
	out := make([]Model, 0, len(models))
	for _, m := range models {
		out = append(out, Model{
			Name:     m.Name,
			Provider: m.Provider,
			Default:  m.Default,
		})
	}
	return out
}
func Resolve(name string, models []m)
