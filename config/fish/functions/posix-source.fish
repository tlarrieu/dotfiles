# bass does it too, through Python: most of a shell's startup, for a single file
function posix-source --description 'Load the variables a bash file exports' --argument-names file
  # --norc: bash reads .bashrc even here when its stdin is a socket
  for entry in (bash --norc -c 'source "$1" >&2; env -0' bash $file | string split0)
    set -l name (string split -m 1 -f 1 = -- $entry)
    # bash's own, and the functions it exports (BASH_FUNC_…%%)
    contains -- $name _ SHLVL PWD OLDPWD; and continue
    string match -qr '^\w+$' -- $name; or continue

    set -l value "$(string replace -r '^[^=]*=' '' -- $entry)"
    test "$$name" = "$value"; and set -qx $name; or set -gx $name $value
  end
end
