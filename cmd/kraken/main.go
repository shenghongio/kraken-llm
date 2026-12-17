package main

import (
	"os"

	"github.com/shenghongio/kraken-llm/internal/cli"
)

func main() {
	// 参数交给cli，并以返回码退出。所有参数解析，错误的输出，退出决策都在internal/cli 里完成.
	os.Exit(cli.New().Run(os.Args[1:]))
}
