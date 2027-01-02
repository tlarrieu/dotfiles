package commands

import (
	"fmt"
	"os"
	"strings"
)

func List() {
	for _, name := range names() {
		fmt.Println(name)
	}
}

func names() (all []string) {
	files, err := os.ReadDir("palettes")
	if err != nil {
		panic(err)
	}

	for _, file := range files {
		name, _ := strings.CutSuffix(file.Name(), ".json")
		all = append(all, name)
	}
	return
}
