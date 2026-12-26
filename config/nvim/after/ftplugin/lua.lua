require('runner').setup({
  main = { args = function() return { cmd = { 'lua', vim.api.nvim_buf_get_name(0) } } end },
  repl = { args = { cmd = 'lua', winbar = ' REPL' }, desc = 'Lua REPL' },
  overrides = {
    {
      patterns = { 'config/awesome/.*.lua' },
      main = { args = { cmd = { 'sh', vim.fn.expand('~/scripts/awesome-test') }, winbar = '  awesome test' }, desc = 'Awesome test' }
    },
  },
})
