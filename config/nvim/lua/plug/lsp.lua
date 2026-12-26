-- Configurations for LSPs can be found here :
-- https://github.com/neovim/nvim-lspconfig/blob/master/lsp

vim.pack.add({
  'https://github.com/hrsh7th/cmp-nvim-lsp',
  'https://github.com/williamboman/mason.nvim',
  'https://github.com/williamboman/mason-lspconfig.nvim',
}, { confirm = false })

---- Mason ---------------------------------------------------------------------

local border = { ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ' }

require('mason').setup({
  ui = {
    border = border,
    height = 0.85,
    icons = {
      package_installed = '',
      package_pending = '󱫬',
      package_uninstalled = '',
    },
    keymaps = {
      toggle_help = 'g?',
      toggle_package_expand = '<cr>',
      toggle_package_install_log = '<cr>',
      install_package = 'i',
      update_package = 'u',
      update_all_packages = 'U',
      check_package_version = 'c',
      check_outdated_packages = 'C',
      uninstall_package = 'x',
      cancel_installation = '<c-c>',
      apply_language_filter = '<c-f>',
    },
  },
})

vim.lsp.config('*', { capabilities = require('cmp_nvim_lsp').default_capabilities() })
vim.lsp.document_color.enable(false)

---- Mason lspconfig -----------------------------------------------------------

require('mason-lspconfig').setup({
  ensure_installed = {
    'rubocop', -- ruby
    'lua_ls',  -- lua
    'gopls',   -- golang
    'bashls',  -- bash
    'jsonls',  -- json
  },
})

vim.api.nvim_create_autocmd('LspAttach', {
  group = vim.api.nvim_create_augroup('UserLspConfig', {}),
  callback = function(ev)
    local client = vim.lsp.get_client_by_id(ev.data.client_id)
    if not client then return end

    client.server_capabilities.semanticTokensProvider = nil

    local conf = { buffer = ev.buf }
    vim.keymap.set('n', 'gD', vim.diagnostic.open_float, conf)
    if client:supports_method('textDocument/hover', ev.buf) then
      vim.keymap.set('n', 'K', function()
        vim.lsp.buf.hover({
          title = '',
          anchor_bias = 'below',
          border = border,
        })
      end, conf)
    end
    if client:supports_method('textDocument/codeAction', ev.buf) then
      vim.keymap.set({ 'n', 'x' }, 'g.', vim.lsp.buf.code_action, conf)
    end
    if client:supports_method('textDocument/rename', ev.buf) then
      vim.keymap.set('n', 'cé', vim.lsp.buf.rename, conf)
    end

    local t = require('telescope.builtin')

    if client:supports_method('textDocument/definition', ev.buf) then
      local results_title = ' LSP definitions'
      vim.keymap.set('n', 'gd',
        function() t.lsp_definitions({ results_title = results_title }) end,
        { buffer = ev.buf, desc = 'Telescope LSP definitions' })
      vim.keymap.set('n', '<c-w>gd',
        function() t.lsp_definitions({ jump_type = 'vsplit', results_title = results_title }) end,
        { buffer = ev.buf, desc = 'Telescope LSP definitions (vertical split)' })
    end

    if client:supports_method('textDocument/references', ev.buf) then
      local results_title = ' LSP references'
      vim.keymap.set('n', 'gr',
        function() t.lsp_references({ results_title = results_title }) end,
        { buffer = ev.buf, desc = 'Telescope LSP references' })
      vim.keymap.set('n', '<c-w>gr',
        function() t.lsp_references({ jump_type = 'vsplit', results_title = results_title }) end,
        { buffer = ev.buf, desc = 'Telescope LSP references (vertical split)' })
    end

    vim.keymap.set('n', '<leader>h', vim.lsp.buf.signature_help, require('helpers').merge({ remap = false }, conf))
    vim.keymap.set('i', '<c-h>', vim.lsp.buf.signature_help, require('helpers').merge({ remap = false }, conf))
  end
})

local icons = { pending = '󰔟', cancel = '󰜺', complete = '' }
local notify_request = function(request)
  local icon = icons[request.type]
  if icon then vim.notify(icon .. ' ' .. request.method) end
end

vim.api.nvim_create_autocmd('LspRequest', {
  callback = function(args)
    local request = args.data.request

    if request.method == 'textDocument/definition' then notify_request(request) end
    if request.method == 'textDocument/references' then notify_request(request) end
  end,
  group = vim.api.nvim_create_augroup('lsp_request_status', {})
})
