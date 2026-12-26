# In place of the vendor's file of the same name, which asks flatpak where its installations are at every shell
if type -q flatpak
  set -gx --path XDG_DATA_DIRS $XDG_DATA_DIRS
  set -q XDG_DATA_DIRS[1]; or set XDG_DATA_DIRS /usr/local/share /usr/share

  for dir in /var/lib/flatpak/exports/share ~/.local/share/flatpak/exports/share
    contains $dir $XDG_DATA_DIRS; or set -p XDG_DATA_DIRS $dir
  end
end
