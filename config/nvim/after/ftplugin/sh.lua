-- What its first line asks for: arrays and [[ fail in sh
local interpreter = function()
  local words = vim.split(vim.fn.getline(1):match('^#!%s*(.+)') or 'sh', '%s+', { trimempty = true })
  if vim.fs.basename(words[1]) == 'env' then table.remove(words, 1) end
  if words[1] == '-S' then table.remove(words, 1) end
  return words
end

require('runner').setup({
  main = {
    args = function()
      local cmd = interpreter()
      local name = vim.fs.basename(cmd[1])
      return { cmd = vim.list_extend(cmd, { vim.api.nvim_buf_get_name(0) }), winbar = '󱆃 ' .. name .. ' %%' }
    end,
    desc = 'Run script',
  },
})
