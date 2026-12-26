vim.opt_local.spell = true

require('runner').setup({
  main = {
    args = function() return { cmd = { 'node', vim.api.nvim_buf_get_name(0) }, winbar = '󰎙 node %%' } end,
    desc = 'node %',
  },
})
