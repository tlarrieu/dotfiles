function fish_user_key_bindings
  fzf_key_bindings

  function fkill
    echo '' > /tmp/fzf.kill
    ps ux | sed 1d | fzf -m -e | awk '{print $2}' > /tmp/fzf.kill

    kill -9 (cat /tmp/fzf.kill) 2> /dev/null
  end

  function fzf-gitbranch
    set -q FZF_CTRL_B_COMMAND; or set -l FZF_CTRL_B_COMMAND "git branch -a | fzf -m > /tmp/fzf.result"
    eval "$FZF_CTRL_B_COMMAND"
    and commandline -i (
      cat /tmp/fzf.result | \
      cut -c3- | \
      sed 's#remotes/origin/##' | \
      tr '\n' ' ' | \
      sed 's# +##'
    )
    commandline -f repaint
    rm -f /tmp/fzf.result
  end

  function fzf-gitfiles
    # -z: the only names git leaves as they are, but relative to the top
    set -l entries (git status --porcelain --no-renames -z | string split0)
    set -l paths (string sub -s 4 -- $entries)
    set -q paths[1]
    and set paths (realpath -smz --relative-to=(pwd -P) -- (git rev-parse --show-toplevel)/$paths | string split0)

    set -l green (set_color green)
    set -l red (set_color red)
    set -l normal (set_color normal)
    set -l lines
    for i in (seq (count $entries))
      set -l index (string sub -l 1 -- $entries[$i])
      set -l worktree (string sub -s 2 -l 1 -- $entries[$i])
      [ "$index" = '?' ]; and set -l staged $red; or set -l staged $green
      set -a lines "$staged$index$red$worktree$normal $paths[$i]"
    end

    set -l selected (
      string join0 -- $lines \
        | fzf --read0 --print0 --ansi --nth=2.. -d ' ' -m -e \
        | string split0 \
        | string sub -s 4 \
        | string escape
    )
    set -q selected[1]; and commandline -i -- "$selected "
    commandline -f repaint
  end

  function fzf-gitsha
    set -q FZF_GIT_LOG_COMMAND; or set -l FZF_GIT_LOG_COMMAND "git lg"
    eval "$FZF_GIT_LOG_COMMAND |\
      fzf --ansi --no-sort --reverse --tiebreak=index -e\
      --preview '~/scripts/fzf-git.sh {}'\
      > /tmp/fzf.result"
    and commandline -i (cat /tmp/fzf.result | grep -o '[a-f0-9]\{7,12\}' | head -1)
    commandline -f repaint
    rm -f /tmp/fzf.result
  end

  function enforce-git
    [ (command git rev-parse --git-dir 2> /dev/null) ]
      and return 0

    return 1
  end

  bind þ 'fkill'
  bind æ 'enforce-git; and fzf-gitsha'
  bind \cb 'enforce-git; and fzf-gitbranch'
  bind \cy 'enforce-git; and fzf-gitfiles'
  bind € edit_command_buffer
  bind \cs 'fish_commandline_prepend sudo'
  bind \eh 'fish_commandline_prepend man'
end
