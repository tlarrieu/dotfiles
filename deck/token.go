package main

import (
	"deck/ui"
	"os/exec"
	"strings"
	"sync"
)

func init() { ui.GhToken = myGhToken }

// myGhToken: my GitHub token, as gh has it, read once ("": none)
var myGhToken = sync.OnceValue(func() string {
	out, err := exec.Command("gh", "auth", "token").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
})
