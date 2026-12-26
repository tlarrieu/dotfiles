stty -ixon 2> /dev/null

set -x SUDO_ASKPASS ~/scripts/sudo-ask-pass
set -x ESCDELAY 0 # remove delay on <esc>, used by ncurses programs

set -l fzf_common_opts '
  --reverse
  --color=bw
  --bind=ctrl-k:kill-line
  --border=none
  --no-scrollbar
  --prompt=" "
'

set -x FZF_DEFAULT_COMMAND "fd --hidden --follow --exclude '.git'"
set -x FZF_DEFAULT_OPTS $fzf_common_opts
set -x FZF_CTRL_T_COMMAND $FZF_DEFAULT_COMMAND
set -x FZF_CTRL_T_OPTS $FZF_DEFAULT_OPTS

set -x SKIM_DEFAULT_OPTIONS '--reverse --multi --color=bw --bind=ctrl-k:kill-line --ansi -p " " --selector '

# steam
set -x STEAM_FORCE_DESKTOPUI_SCALING 1.5

# rbenv
if type rbenv > /dev/null 2>&1
  source (rbenv init - | psub)
end

# Postgres
set PGHOST localhost

# EDITOR
set -g -x EDITOR nvim

# BROWSER
set -g -x BROWSER browser-kiosk

# MANPAGER
set -g -x MANPAGER 'nvim +Man!'

# Go
set -x -U GOPATH $HOME/go

# LUA
set -x LUA_PATH $LUA_PATH "$HOME/lua/?.lua;;"

# PATH
set -x PATH $HOME/bin $PATH
set -x PATH $HOME/scripts $PATH
set -x PATH $PATH $HOME/apps
set -x PATH $PATH $HOME/apps/ignore
set -x PATH $PATH $HOME/.local/bin
set -x PATH $PATH $GOPATH/bin
set -x PATH $PATH $HOME/.cargo/bin

# dircolors
eval (dircolors -c ~/.dir_colors)

# TERM
set -gx TERM xterm-kitty

# ssh-agent: 1Password's, else the session's (services/session-ssh-agent.service)
if [ -S ~/.1password/agent.sock ]
  set -gx SSH_AUTH_SOCK ~/.1password/agent.sock
else
  set -gx SSH_AUTH_SOCK $XDG_RUNTIME_DIR/session-ssh-agent.sock
end

# fundle
fundle plugin 'edc/bass'
fundle plugin 'acomagu/fish-async-prompt'
fundle init

if [ -f ~/.env ]
  source ~/.env
end

# Spec runs numbered by TEST_ENV_NUMBER (e.g. Claude agents, see
# deck agent worktree) need Redis databases of their own, which the
# cache cluster docker.env points to (in conf.d) cannot provide
if set -q TEST_ENV_NUMBER
  set -e REDIS_CACHE_CLUSTER_URL
end
