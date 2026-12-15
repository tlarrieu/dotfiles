-- Source local nvimrc on save
vim.api.nvim_create_autocmd('BufWritePost', {
  pattern = '.nvim.lua',
  callback = function()
    vim.secure.trust({ action = 'allow', bufnr = 0 })
    vim.cmd.source('.nvim.lua')
  end,
})

-- Balance splits size upon changing host window size
vim.api.nvim_create_autocmd('VimResized', { callback = function() vim.api.nvim_input('<esc><c-w>=') end })

-- Do not show listchars on certain filetypes. On BufWinEnter too: a plugin may set a buffer's filetype before opening
-- a window on it (codediff's explorer), FileType then firing with another window current
local no_list = { help = true, man = true, ['codediff-explorer'] = true, floggraph = true }
vim.api.nvim_create_autocmd('BufWinEnter', {
  callback = function(ctx) if no_list[vim.bo[ctx.buf].filetype] then vim.opt_local.list = false end end
})

vim.api.nvim_create_autocmd('FileType', {
  callback = function(ctx)
    -- Do not insert comments upon <cr> or o/O
    vim.opt_local.formatoptions:remove({ 'o', 'r' })

    if no_list[ctx.match] then vim.opt_local.list = false end

    local ft_after_path = vim.fs.joinpath(vim.fn.stdpath('config'), 'after', 'ftplugin', ctx.match .. '.lua')
    local ft_path = vim.fs.joinpath(vim.fn.stdpath('config'), 'ftplugin', ctx.match .. '.lua')
    local edit = function(path) return function() vim.cmd.vsplit(path) end end
    vim.keymap.set('n', '<leader>ef', edit(ft_after_path), { buffer = ctx.buf })
    vim.keymap.set('n', '<leader>eF', edit(ft_path), { buffer = ctx.buf })
  end
})

-- Toggle relative numbering for active window only
vim.api.nvim_create_autocmd({ 'WinEnter', 'BufEnter' },
  { callback = function() if vim.wo.number then vim.wo.relativenumber = true end end })
vim.api.nvim_create_autocmd('WinLeave', { callback = function() vim.wo.relativenumber = false end })

-- highlight yank
vim.api.nvim_create_autocmd('TextYankPost',
  { callback = function() vim.hl.on_yank({ higroup = "Visual", timeout = 200, on_visual = false }) end })

-- set git root directory as local working directory (useful when editing snippets on the fly for instance)
vim.api.nvim_create_autocmd('BufEnter', {
  callback = function()
    local path = vim.system({
      'git',
      '-C',
      vim.fs.dirname(vim.fn.resolve(vim.fn.expand('%'))),
      'rev-parse',
      '--show-toplevel',
    }):wait().stdout:gsub('\n', '')
    if path ~= '' then vim.cmd.lcd(path) end
  end,
})

-- auto hide statusline when entering command line
vim.api.nvim_create_autocmd('CmdlineEnter', { callback = function() vim.opt.laststatus = 0 end })
vim.api.nvim_create_autocmd('CmdlineLeave', { callback = function() vim.opt.laststatus = 3 end })
