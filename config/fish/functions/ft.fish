function now
  hledger bal --pager=N --empty --pretty=no -N $argv | sed -E 's/(assets|assets:check|expenses|assets:savings)://'
end

function up
  hledger areg $argv 'expr:tag:generated-transaction OR status:!' --fore=tomorrow..14days type:LCX -w 116
  set_color -d brblack
  echo
  hledger bal $argv -p today -C -H -N --pretty=no
  set_color normal
end

function forecast
  ft bs --fore=tomorrow.. $argv
end

function ft
  set -l flags
  switch $argv[1]
  case open
    # Start the finances dashboard unless it is already running, detached from this terminal.
    set -l finances ~/dev/finances/finances
    if not pgrep -x finances >/dev/null; and test -x $finances
      setsid -f $finances >/dev/null 2>&1 </dev/null
    end
    return
  case edit
    ft open
    nvim -p (readlink -f ~/.hledger/current.journal)
    return
  case bal bs bse is cf roi
    if [ $argv[1] = bse ]
      # resolve accounting equation
      set flags $flags --alias '/^(income|expenses)/=equity:\1'
    end
  case areg reg
    set flags $flags -w (math "min $COLUMNS,100")
  case sum
    echo -e "\e[32m• Current checking balance (checked transactions only) --------------------\e[0m"
    now -p today -N -C -H assets:check:societe-generale assets:cash assets:swile assets:amazon
    tput setaf 9
    echo -e "• Pending transfers balance -----------------------------------------------"
    tput setaf 0
    now -p today -N -H -P equity:transfers
    echo -e "\e[33m• Pending checking balance (all transactions) -----------------------------\e[0m"
    now -p today..15days -N -H assets:cash assets:check:societe-generale assets:swile
    echo -e "\e[34m• Current savings balance -------------------------------------------------\e[0m"
    now -p today..15days -N -H assets:savings:societe-generale
    echo -e "\e[31m• Current mortgage balance ------------------------------------------------\e[0m"
    now -p today..15days -N -H liabilities:loans:house
    return
  case now
    echo -e "\e[32m• Current checking balance (checked transactions only) -----\e[0m"
    now -p today -C -H assets:check:societe-generale assets:cash assets:swile assets:amazon
    echo -e "\e[33m• Pending checking balance (all transactions) --------------\e[0m"
    now -p today..15days -H assets:cash assets:check:societe-generale assets:swile
    tput setaf 9
    echo -e "• Pending transfers balance --------------------------------"
    tput setaf 0
    now -p today -H -P equity:transfers
    echo -e "\e[31m• Current mortgage balance ---------------------------------\e[0m"
    now -p today..15days -N -H liabilities:loans:house
    echo -e "\e[34m• Current savings balance ----------------------------------\e[0m"
    now -p today..15days -H assets:savings:societe-generale
    echo -e "\e[35m• Monthly envelopes ----------------------------------------\e[0m"
    now -p thismonth expenses:groceries expenses:restaurant expenses:leisure expenses:books expenses:car
    echo -e "\e[35m• Yearly envelopes -----------------------------------------\e[0m"
    now -p thisyear --depth 2 expenses:clothing expenses:gifts expenses:groceries expenses:restaurant expenses:books expenses:home expenses:car
    return
  case inv
    echo -e "\e[33mInvestigate\e[0m"
    ft print tag:investigate
    return
  case up upcoming
    echo -e "\e[33mUpcoming transactions (forecasted OR pending)\e[0m"
    up assets:check:societe-generale:joint
    return
  case bud budget
    ft bal expenses --budget --empty -p 2monthago..nextmonth -M
    return
  case inc income
    ft is -p 2monthago..3months --fore=tomorrow.. -M --depth 2
    return
  case we weeks
    forecast -W -p today..30days
    return
  case mo months
    forecast -M -p 1..6months
    return
  case ye year
    forecast -M -p thisyear --color=always | less -RS
    return
  end

  set fish_trace 1
  hledger $argv $flags
end
