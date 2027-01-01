// Package ui: what deck draws with, nothing of deck's own in it: its theme and
// text helpers, markdown, code and diffs, images in kitty, the picker and its
// calendar, a text box's mouse. An app drives it and keeps the state.
//
// Styles are the package's variables, the theme's: LoadTheme(file).Apply(),
// UseMode. One theme at a time, applied and read on the program's goroutine.
package ui
