package commands

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"text/template"

	"github.com/tlarrieu/coloriage/colors"
)

type Mapping struct {
	app       string
	dir       []string
	extension string
}

func Apply(name string) {
	if err := build(name); err != nil {
		fmt.Println(err)
		fmt.Println("run `coloriage list` to see available palettes")
		os.Exit(1)
	}
	Refresh()
}

func mappings() ([]Mapping, error) {
	homedir, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	config := filepath.Join(homedir, ".config")

	return []Mapping{
		{app: "nvim", dir: []string{config, "nvim", "lua", "colors", "palettes"}, extension: ".lua"},
		{app: "awesome", dir: []string{config, "awesome", "colors"}, extension: ".lua"},
		{app: "kitty", dir: []string{config, "kitty"}, extension: "-theme.auto.conf"},
		{app: "fish", dir: []string{config, "fish", "themes"}, extension: ".theme"},
		{app: "rofi", dir: []string{config, "rofi"}, extension: ".rasi"},
		{app: "zathura", dir: []string{config, "zathura"}},
		{app: "chrome", dir: []string{homedir, ".chrome_colors"}},
		{app: "nsxiv", dir: []string{homedir, ".Xresources.d", "nsxiv"}},
		{app: "claude", dir: []string{homedir, ".claude", "colors"}, extension: ".json"},
		{app: "deck", dir: []string{config, "deck"}, extension: ".json"},
	}, nil
}

// file: where an app's theme goes, for a variant (light, dark)
func (m Mapping) file(variant string) string {
	return filepath.Join(filepath.Join(m.dir...), variant+m.extension)
}

func build(name string) (err error) {
	theme, err := colors.LoadTheme(name)
	if err != nil {
		return
	}

	all, err := mappings()
	if err != nil {
		return
	}

	if err = os.RemoveAll("theme"); err != nil {
		return
	}

	for _, mapping := range all {
		for _, variant := range []string{"light", "dark"} {
			if err = mapping.apply(variant, theme.Of(variant)); err != nil {
				return
			}
		}
	}

	return
}

func (m Mapping) apply(variant string, palette colors.Palette) error {
	out, err := render(m.app, variant, palette)
	if err != nil {
		return err
	}
	file := m.file(variant)
	if err := os.MkdirAll(filepath.Dir(file), os.ModePerm); err != nil {
		return err
	}
	return os.WriteFile(file, out, 0o644)
}

// render: an app's theme
func render(app, variant string, palette colors.Palette) ([]byte, error) {
	path := filepath.Join("templates", app+".tmpl")
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	tmpl, err := template.New(path).Funcs(template.FuncMap{
		"bare": func(c colors.Color) string {
			return colors.ToHex(c)[1:]
		},
		"rgb": func(c colors.Color) string {
			return colors.ToRGB(c)
		},
		// c blended into to: f of c, the rest of to
		"blend": func(c, to colors.Color, f float64) colors.Color {
			return colors.Blend(c, to, float32(f))
		},
		"variant": func() string {
			return variant
		},
	}).Parse(string(raw))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	err = tmpl.Execute(&out, palette)
	return out.Bytes(), err
}
