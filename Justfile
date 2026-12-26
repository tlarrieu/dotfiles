@_usage:
  just -l

[group("system"), doc("show system information")]
@info:
  uname -a
  echo
  nvim --version
  echo
  tree-sitter --version
  echo
  awesome --version
  echo
  kitty --version

alias boot := bootstrap
[doc("bootstrap the system: install packages, link configuration files, enable services...")]
@bootstrap: (pending "boostrapping: running...") \
  packages \
  fonts \
  links \
  deck \
  templates \
  services \
  X11 \
  shell \
  crontab \
  root \
  && (success "bootstrapping: done.")

alias ln := links
[group("config/links"), doc("link configuration files into ~/.config/ (and override)")]
links: (pending "configuration: linking files...") && (success "configuration: done.") coloriage
  #!/usr/bin/env bash
  set -euo pipefail
  shopt -s dotglob # include hidden files in globbing

  # Drop the links in <dir> to what's gone from <source> (renamed or deleted here): dangling, they'd stay forever
  prune() { find "$1" -maxdepth 1 -xtype l -lname "*/$(basename "$PWD")/$2/*" -print -delete; }

  for name in home/*; do ln -rsfFT "$name" ~/"$(basename $name)"; done
  prune ~ home

  mkdir -p ~/.config
  for name in config/*; do ln -rsfFT "$name" ~/."$name"; done
  prune ~/.config config

  # Claude Code's own instructions, for every project (its settings go by
  # --settings, see config/fish/functions/claude.fish)
  mkdir -p ~/.claude
  ln -rsfT config/claude/CLAUDE.md ~/.claude/CLAUDE.md
  mkdir -p ~/.claude/skills
  ln -rsfT config/claude/skills/deck-note ~/.claude/skills/deck-note

  mkdir -p ~/.local/share/applications
  for name in local/share/applications/*; do ln -rsfFT "$name" ~/."$name"; done
  prune ~/.local/share/applications local/share/applications

  mkdir -p ~/scripts
  for name in scripts/*; do ln -rsfFT "$name" ~/"$name"; done
  prune ~/scripts scripts

  git config --global core.excludesFile ~/.gitignore
  [ -f ~/.profile ] && rm ~/.profile || /bin/true

[group("config/links"), doc("link X11 configuration files into /etc/X11/ (and override)")]
@X11: (pending "X11: linking files...") && (success "X11: done.")
  for name in xorg.conf.d/*; do sudo ln -rsfFT $name /etc/X11/$name || exit 1; done

alias c := coloriage
[group("config/links"), doc("build coloriage tool")]
@coloriage: (pending "coloriage: applying...") && (success "coloriage: done.")
  cd coloriage && just build && just apply

[group("config/links"), doc("build deck, the agents and pull requests hub (Ctrl+Space, see config/awesome/keymaps.lua)")]
@deck: (pending "deck: building...") && (success "deck: done.")
  cd deck && just build

alias cp := templates
[group("config/templates"), doc("deploy templates (but don't override)")]
templates: (template ".xsettingsd") \
  (template ".config/zathura/theme") \
  (template ".config/rofi/variant.rasi")

[group("config/templates"), doc("link root configuration into /root/ (and override)")]
root: (pending "root configuration: linking files...") && (success "root configuration: done.")
  sudo cp templates/root/.bashrc /root/.bashrc
  sudo mkdir -p /root/.config/nvim
  sudo cp templates/root/nvim.lua /root/.config/nvim/init.lua

alias pkg := packages
[group("system"), doc("install dependencies and single packages")]
packages: (pending "packages: installing...") && (success "packages: done.")
  #!/usr/bin/env bash
  set -euo pipefail
  if builtin type -P pacman > /dev/null; then # Arch Linux
    just success "Arch Linux detected, installing packages with yay..."
    sudo pacman -S --color always --needed --noconfirm yay
    yay -S --color always --needed --noconfirm $(cat ./packages/arch.txt | grep -v "#")
    just neovim nsxiv
  elif builtin type -P apt > /dev/null; then # Ubuntu
    just success "Ubuntu detected, installing packages with apt..."
    sudo cp ./packages/sources.list /etc/apt/sources.list.d/ubuntu.sources
    sudo apt update
    sudo apt install -y $(cat ./packages/ubuntu.txt | grep -v "#")
    mkdir -p ~/bin
    ln -sfFT /usr/bin/fdfind ~/bin/fd
    just neovim awesome picom kitty nsxiv
  else
    echo "{{RED}}Unsupported distribution.{{NORMAL}}"
    exit 1
  fi

[group("deps/prebuilt"), doc("install tree-sitter")]
tree-sitter: (pending "tree-sitter: downloading...") && (success "tree-sitter: done.")
  #!/usr/bin/env bash
  set -euo pipefail
  VERSION="v0.26.8"
  ZIPNAME="tree-sitter-cli-linux-x64.zip"
  SOURCE="https://github.com/tree-sitter/tree-sitter/releases/download/$VERSION/$ZIPNAME"
  TARGET="$HOME/.local/share/tree-sitter/$VERSION"
  BIN="tree-sitter"
  [ -d "$TARGET" ] && exit 0
  mkdir -p "$TARGET" ~/bin
  trap 'rm -rf "$TARGET"' ERR # left half installed, it would pass for done next time
  if ! wget --quiet $SOURCE -O "$TARGET/$ZIPNAME"; then
    just error "tree-sitter: download failed."
    rm -rf $TARGET
    exit 1
  fi
  cd $TARGET
  unzip $ZIPNAME > /dev/null
  rm $ZIPNAME
  chmod +x $BIN
  ln -rsfFT $BIN ~/bin/$BIN

alias nvim := neovim
[group("deps/sources"), doc("build neovim from sources")]
neovim: (pending "neovim: building...") tree-sitter (clone "neovim/neovim" "~/git/neovim") && (success "neovim: done.")
  #!/usr/bin/env bash
  set -euo pipefail
  cd ~/git/neovim
  git fetch --tags --force
  git checkout stable
  rm -rf build
  make CMAKE_BUILD_TYPE=RelWithDebInfo
  if builtin type -P apt > /dev/null; then # Ubuntu
    cd build
    cpack -G DEB
    sudo dpkg -i nvim-linux-x86_64.deb
  else
    sudo make install
  fi

[group("deps/sources"), doc("build awesome from sources")]
awesome: (pending "awesome: building...") (clone "awesomewm/awesome" "~/git/awesome") && (success "awesome: done.")
  #!/usr/bin/env bash
  set -euo pipefail
  cd ~/git/awesome
  git clean -f
  git checkout .
  make package
  cd build
  sudo apt install -y ./*.deb
  sudo cp ~/git/awesome/awesome.desktop /usr/share/xsessions/awesome.desktop

[group("deps/sources"), doc("build picom from sources")]
picom: (pending "picom: building...") (clone "yshui/picom" "~/git/picom") && (success "picom: done.")
  #!/usr/bin/env bash
  set -euo pipefail
  cd ~/git/picom
  meson setup --buildtype=release build
  ninja -C build
  sudo ninja -C build install

[group("deps/sources"), doc("build kitty from sources")]
kitty: (pending "kitty: building...") (clone "kovidgoyal/kitty" "~/git/kitty") && (success "kitty: done.")
  #!/usr/bin/env bash
  set -euo pipefail
  cd ~/git/kitty
  git fetch --tags --force
  git checkout v0.48.2
  ./dev.sh build
  ln -sf ~/git/kitty/kitty/launcher/kitty ~/bin/kitty
  ln -sf ~/git/kitty/kitty/launcher/kitten ~/bin/kitten

[group("deps/sources"), doc("build nsxiv from sources")]
nsxiv: (pending "nsxiv: building...") (clone "nsxiv/nsxiv" "~/git/nsxiv") && (success "nsxiv: done.")
  #!/usr/bin/env bash
  set -euo pipefail
  cd ~/git/nsxiv
  ln -sf ~/git/dotfiles/build/nsxiv/config.h ~/git/nsxiv/config.h
  make
  ln -sf ~/git/nsxiv/nsxiv ~/bin/nsxiv

[group("system"), doc("install fonts (Caskaydia Cove)")]
fonts:
  #!/usr/bin/env bash
  set -euo pipefail
  ZIPNAME="CascadiaCode.zip"
  TMP="/tmp/$ZIPNAME"
  DIR="$HOME/.fonts/CaskaydiaCove"
  VERSION="3.5.1"
  wget --quiet https://github.com/ryanoasis/nerd-fonts/releases/download/v$VERSION/$ZIPNAME -O $TMP
  rm -rf $DIR
  mkdir -p $DIR
  cd $DIR
  unzip $TMP
  fc-cache -fr

[group("system"), doc("enable lightdm, NetworkManager, mpd, an ssh-agent (without 1Password) & active timedatectl's ntp")]
services: (pending "services: enabling...") && (success "services: done.")
  -sudo systemctl enable lightdm NetworkManager
  @mkdir -p ~/.local/share/mpd
  -systemctl --user enable --now mpd
  -command -v 1password > /dev/null || { systemctl --user link "$PWD/services/session-ssh-agent.service" && systemctl --user enable --now session-ssh-agent; }
  -sudo timedatectl set-ntp true

alias sh := shell
[group("system"), doc("set user shell")]
shell bin="/usr/bin/fish":
  #!/usr/bin/env bash
  [ "$SHELL" = "{{bin}}" ] && exit 0
  [ ! -x "{{bin}}" ] && just error "Error: \'{{bin}}\' is not executable" && exit 1
  chsh -s {{bin}}

[group("system"), doc("install crontab (override existing ones)")]
crontab:
  #!/usr/bin/env sh
  crontab > /dev/null <<-CRONTAB
  DISPLAY=:0
  DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus
  PATH=/usr/bin:/bin:/snap/bin:$HOME/apps

  0 19 * * * ~/git/dotfiles/coloriage/coloriage set dark
  0 9 * * * ~/git/dotfiles/coloriage/coloriage set light
  CRONTAB

[group("other/repos"), doc("clone every repos")]
repos: curriculum neorg rss accounting

[group("other/repos"), doc("clone curriculum")]
curriculum: (clone "tlarrieu/curriculum" "~/Documents/curriculum" "ssh://git@")

[group("other/repos"), doc("clone personal wiki")]
neorg: (clone "tlarrieu/notes" "~/.neorg" "ssh://git@")

[group("other/repos"), doc("clone RSS streams")]
rss: (clone "tlarrieu/rss" "~/git/rss" "ssh://git@")
  cd ~/git/rss && just link

[group("other/repos"), doc("clone accounting ledgers")]
accounting: (clone "tlarrieu/accounting" "~/git/accounting" "ssh://git@")
  cd ~/git/accounting && just link

[group("other/repos"), doc("clone finances app")]
finances: (clone "tlarrieu/finances" "~/dev/finances" "ssh://git@")
  cd ~/dev/finances && just build

# ------------------------------------------------------------------------------
# helpers
# ------------------------------------------------------------------------------

[private]
template name:
  @cp --update=none templates/{{name}} ~/{{name}}

[private]
@clone repo target protocol="https://":
  [ -d {{target}} ] || just do_clone {{repo}} {{target}} {{protocol}}

[private]
@do_clone repo target protocol="https://": (pending repo + ": cloning...") && (success repo + ": done.")
  git clone {{protocol}}github.com/{{repo}}.git {{target}}

[private]
@pending label: (say YELLOW "󰔟 " + label)

[private]
@success label: (say GREEN " " + label)

[private]
@error label: (say RED " " + label)

[private]
say color label:
  @echo {{color + ITALIC + label + NORMAL}}
