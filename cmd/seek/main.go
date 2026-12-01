// Command seek searches the web from the terminal and answers with the
// model provider you choose.
package main

import (
	"os"

	"seek/internal/app"
)

func main() {
	os.Exit(app.Run())
}
