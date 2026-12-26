package commands

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func Toggle() {
	SetMode(invert(getMode()))
}

func Refresh() {
	SetMode(getMode())
}

func writeMode(data string, path ...string) {
	os.WriteFile(filepath.Join(path...), []byte(data), 0644)
}

func SetMode(mode string) {
	homedir, err := os.UserHomeDir()
	if err != nil {
		panic(err)
	}
	configdir := filepath.Join(homedir, ".config")

	writeMode(`Net/ThemeName "`+gtkTheme(mode)+`"`, homedir, ".xsettingsd")
	exec.Command("xsettingsd").Start()
	exec.Command("gsettings", "set", "org.gnome.desktop.interface", "color-scheme", "prefer-"+mode).Run()

	exec.Command("pkill", "--signal", "USR1", "kitty").Start()
	exec.Command("pkill", "--signal", "USR1", "nvim").Start()
	cmd := exec.Command("fish", "-c", "fish_config theme save "+mode)
	cmd.Stdin = strings.NewReader("y")
	cmd.Start()

	exec.Command("awesome-client", "require('theme').config(); require('panel').reset()").Start()
	exec.Command("browser-setup", mode).Start()

	claudedir := filepath.Join(homedir, ".claude")
	exec.Command("ln", "-sf",
		filepath.Join(claudedir, "colors", mode+".json"),
		filepath.Join(claudedir, "themes", "system.json"),
	).Start()

	// deck watches its directory, for the link changing
	deckdir := filepath.Join(configdir, "deck")
	exec.Command("ln", "-sf", filepath.Join(deckdir, mode+".json"), filepath.Join(deckdir, "theme.json")).Start()

	writeMode(`@import "`+mode+`"`, configdir, "rofi", "variant.rasi")
	writeMode("include "+mode, configdir, "zathura", "theme")
	writeMode("#include \"nsxiv/"+mode+"\"", homedir, ".Xresources.d", "nsxiv.xresources")
	exec.Command("xrdb", filepath.Join(homedir, ".Xresources")).Start()

	wallpaper := filepath.Join(homedir, "Pictures", "wallpapers", "wallpaper-"+mode)
	fehbg := filepath.Join(homedir, ".fehbg")
	if _, err := os.Stat(wallpaper); err == nil {
		exec.Command("feh", "--bg-fill", wallpaper).Start()
	} else if _, err := os.Stat(fehbg); err == nil {
		exec.Command(fehbg).Start()
	}
}

func getMode() string {
	res, err := exec.Command("gsettings", "get", "org.gnome.desktop.interface", "color-scheme").Output()
	if err != nil {
		return "light"
	}
	res = res[8 : len(res)-2]
	return string(res)
}

func gtkTheme(mode string) string {
	theme, fallback := "Nightfox-Light", "Adwaita"
	if mode == "dark" {
		theme, fallback = "Nordic", "Adwaita-dark"
	}
	if gtkThemeInstalled(theme) {
		return theme
	}
	return fallback
}

func gtkThemeInstalled(name string) bool {
	homedir, _ := os.UserHomeDir()
	for _, dir := range []string{
		filepath.Join(homedir, ".themes"),
		filepath.Join(homedir, ".local", "share", "themes"),
		"/usr/share/themes",
	} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}

func invert(mode string) string {
	switch mode {
	case "light":
		return "dark"
	case "dark":
		return "light"
	default:
		panic("Unrecognized mode: " + mode)
	}
}
