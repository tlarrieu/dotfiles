package glyphs

import (
	"cmp"
	"path/filepath"
	"strings"
)

// FileKind: a file's glyph as my nvim shows it, its filetype as nvim names
// it ("": none of nvim's)
type FileKind struct{ Glyph, Filetype string }

// keys: a file name or an extension, lowered
var Files = map[string]FileKind{
	".rb":                 {"󰴭", "ruby"},            // U+F0D2D
	"gemfile":             {"󰴭", "ruby"},            // U+F0D2D
	".gemspec":            {"󰴭", "ruby"},            // U+F0D2D
	".ru":                 {"󰴭", "ruby"},            // U+F0D2D
	"config.ru":           {"󰴭", "ruby"},            // U+F0D2D
	".jbuilder":           {"󰴭", "ruby"},            // U+F0D2D
	".irbrc":              {"󰴭", "ruby"},            // U+F0D2D
	".irbrc.local":        {"󰴭", "ruby"},            // U+F0D2D
	".pryrc":              {"󰴭", "ruby"},            // U+F0D2D
	".pryrc.local":        {"󰴭", "ruby"},            // U+F0D2D
	".rake":               {"󰣖", "ruby"},            // U+F08D6
	"rakefile":            {"󰣖", "ruby"},            // U+F08D6
	".erb":                {"󰅴", "eruby"},           // U+F0174
	"routes.rb":           {"󰑪", "ruby"},            // U+F046A
	"seeds.rb":            {"󰹢", "ruby"},            // U+F0E62
	"database.yml":        {"󱙋", "yaml"},            // U+F164B
	".ruby-version":       {"󰎠", ""},                // U+F03A0
	".ruby-gemset":        {"󰹢", ""},                // U+F0E62
	".rubocop.yml":        {"", "yaml"},            // U+E64F
	".html":               {"󰗀", "html"},            // U+F05C0
	".templ":              {"󰗀", "templ"},           // U+F05C0
	".gotmpl":             {"󰗀", ""},                // U+F05C0
	".mjml":               {"󰅴", ""},                // U+F0174
	".css":                {"󰐣", "css"},             // U+F0423
	".scss":               {"󰐣", "scss"},            // U+F0423
	".js":                 {"", "javascript"},      // U+E60C
	".mjs":                {"", "javascript"},      // U+E60C
	".ts":                 {"", "typescript"},      // U+E628
	".tsx":                {"", "typescriptreact"}, // U+E628
	".jsx":                {"󰜈", "javascriptreact"}, // U+F0708
	".test.jsx":           {"󰜈", "javascriptreact"}, // U+F0708
	".spec.jsx":           {"󰜈", "javascriptreact"}, // U+F0708
	".test.tsx":           {"󰜈", "typescriptreact"}, // U+F0708
	".spec.tsx":           {"󰜈", "typescriptreact"}, // U+F0708
	"tailwind.config.js":  {"󱏿", "javascript"},      // U+F13FF
	"package.json":        {"", "json"},            // U+EB29
	"robots.txt":          {"󱚝", "robots"},          // U+F169D
	"favicon.ico":         {"", ""},                // U+F005
	"favicon_dev.ico":     {"", ""},                // U+F005
	"favicon_staging.ico": {"", ""},                // U+F005
	".go":                 {"󰟓", "go"},              // U+F07D3
	"go.mod":              {"󰐱", "gomod"},           // U+F0431
	"go.sum":              {"󰎠", "gosum"},           // U+F03A0
	".mod":                {"", "modsim3"},         // U+E65E
	".lua":                {"󰢱", "lua"},             // U+F08B1
	".sh":                 {"󱆃", "sh"},              // U+F1183
	".bash":               {"󱆃", "bash"},            // U+F1183
	".bashrc":             {"󱆃", "sh"},              // U+F1183
	".zsh":                {"", "zsh"},             // U+E795
	".fish":               {"󰈺", "fish"},            // U+F023A
	".py":                 {"", "python"},          // U+E606
	".sql":                {"", "sql"},             // U+E706
	".ml":                 {"", "ocaml"},           // U+E67A
	".mli":                {"", "ocaml"},           // U+E67A
	"dune":                {"", "dune"},            // U+E2A6
	"dune-project":        {"", "dune"},            // U+E2A6
	".c":                  {"", "c"},               // U+E61E
	".cpp":                {"", "cpp"},             // U+E61D
	".hs":                 {"󰲒", "haskell"},         // U+F0C92
	".rs":                 {"", "rust"},            // U+E68B
	".lisp":               {"", "lisp"},            // U+E6B0
	".java":               {"", "java"},            // U+F0F4
	".jar":                {"", ""},                // U+F0F4
	".pl":                 {"", "perl"},            // U+E67E
	".vim":                {"", "vim"},             // U+E7C5
	".tex":                {"", "plaintex"},        // U+E69B
	".typ":                {"", "typst"},           // U+F37F
	".gabc":               {"󰽲", ""},                // U+F0F72
	".md":                 {"", "markdown"},        // U+F48A
	".txt":                {"", "text"},            // U+F15C
	".log":                {"", ""},                // U+F18D
	".json":               {"󰅩", "json"},            // U+F0169
	".yml":                {"󰷐", "yaml"},            // U+F0DD0
	".yaml":               {"󰷐", "yaml"},            // U+F0DD0
	".toml":               {"", "toml"},            // U+E6B2
	".edi":                {"󱡠", ""},                // U+F1860
	".edifact":            {"󱡠", ""},                // U+F1860
	".ledger":             {"󰭣", "ledger"},          // U+F0B63
	"license":             {"󰿃", "text"},            // U+F0FC3
	".exe":                {"", ""},                // U+EAE8
	".lock":               {"󰈡", ""},                // U+F0221
	"package-lock.json":   {"󰈡", "json"},            // U+F0221
	".png":                {"", ""},                // U+E60D
	".jpg":                {"", ""},                // U+E60D
	".jpeg":               {"", ""},                // U+E60D
	".gif":                {"", ""},                // U+E60D
	".svg":                {"", "svg"},             // U+E60D
	".ico":                {"", ""},                // U+E60D
	"makefile":            {"󱌣", "make"},            // U+F1323
	".mk":                 {"󱌣", "make"},            // U+F1323
	"justfile":            {"", "just"},            // U+F0AD
	"dockerfile":          {"", "dockerfile"},      // U+E650
	"docker-compose.yml":  {"", "yaml"},            // U+E650
	".dockerignore":       {"", "gitignore"},       // U+E650
	".gitignore":          {"", "gitignore"},       // U+E668
	".gitconfig":          {"", "gitconfig"},       // U+E65D
	".gitmodules":         {"", "gitconfig"},       // U+E65D
	".gitattributes":      {"", "gitattributes"},   // U+E65D
	".keep":               {"", "text"},            // U+F417
	".ignore":             {"", "gitignore"},       // U+E668
	".rgignore":           {"", "gitignore"},       // U+E668
	".fdignore":           {"", "gitignore"},       // U+E668
	".conf":               {"", ""},                // U+E615
	".ini":                {"", "dosini"},          // U+E615
	".kitty":              {"󰄛", ""},                // U+F011B
	".desktop":            {"󱕷", "desktop"},         // U+F1577
	".dircolors":          {"󰌁", "dircolors"},       // U+F0301
	".dir_colors":         {"󰌁", "dircolors"},       // U+F0301
	"xorg.conf":           {"", "xf86conf"},        // U+F369
	".xresources":         {"", "xdefaults"},       // U+F369
	".xdefaults":          {"", "xdefaults"},       // U+F369
	".xprofile":           {"", "sh"},              // U+F369
	".neomuttrc":          {"", "neomuttrc"},       // U+E615
	"neomuttrc":           {"", "neomuttrc"},       // U+E615
	"mailcap":             {"", "mailcap"},         // U+E615
	"zathurarc":           {"", "zathurarc"},       // U+E615
}

// File: a file's glyph, its kind not known (fa file lines, as my nvim's)
const File = ""

// by name, else its longest extension known (.test.tsx before .tsx), any
// case, as nvim's
func OfFile(path string) FileKind {
	name := strings.ToLower(filepath.Base(path))
	ext := filepath.Ext(name)
	k, ok := Files[name]
	for i := 0; i < len(name) && !ok; i++ {
		if name[i] == '.' {
			k, ok = Files[name[i:]]
		}
	}
	if !ok {
		k.Glyph = File
	}
	if k.Filetype == "" {
		k.Filetype = cmp.Or(strings.TrimPrefix(ext, "."), "text")
	}
	return k
}
