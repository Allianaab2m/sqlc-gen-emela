// Command sqlc-gen-emela is a sqlc plugin that generates Emela functions for queries, on the
// effects of github.com/emela-lang/x/sql.
package main

import (
	"github.com/sqlc-dev/plugin-sdk-go/codegen"
)

func main() {
	codegen.Run(generate)
}
