--[[--
This is a KOReader template plugin.

@module koplugin.__PROJECT_NAME_PASCAL__
]]

local Dispatcher = require("dispatcher")
local InfoMessage = require("ui/widget/infomessage")
local UIManager = require("ui/uimanager")
local WidgetContainer = require("ui/widget/container/widgetcontainer")
local _ = require("gettext")

local __PROJECT_NAME_PASCAL__ = WidgetContainer:extend {
    -- PluginLoader replaces this with the name of the .koplugin directory.
    name = "__PROJECT_NAME__",
    -- Set to true if the plugin should only be loaded while reading a document.
    is_doc_only = false,
}

-- Register actions so the plugin can be triggered by gestures, hotkeys, etc.
function __PROJECT_NAME_PASCAL__:onDispatcherRegisterActions()
    -- Flags such as general, reader, filemanager, device and separator control
    -- where the action is made available; "none" is the usual category for plugins.
    Dispatcher:registerAction("__PROJECT_NAME_SNAKE___action",
        { category = "none", event = "__PROJECT_NAME_PASCAL__", title = _("__PROJECT_NAME_TITLE__"), general = true, })
end

-- Called by PluginLoader when the plugin is instantiated.
function __PROJECT_NAME_PASCAL__:init()
    self:onDispatcherRegisterActions()
    self.ui.menu:registerToMainMenu(self)
end

-- Add the plugin entry to the main menu. "sorting_hint" places the entry in a
-- section; "more_tools" is the section used by optional tools.
function __PROJECT_NAME_PASCAL__:addToMainMenu(menu_items)
    menu_items["__PROJECT_NAME_SNAKE__"] = {
        text = _("__PROJECT_NAME_TITLE__"),
        sorting_hint = "more_tools",
        -- a callback when tapping
        callback = function()
            UIManager:show(InfoMessage:new {
                text = _("Hello from __PROJECT_NAME_TITLE__"),
            })
        end,
    }
end

-- Handler for the Dispatcher event registered above.
function __PROJECT_NAME_PASCAL__:on__PROJECT_NAME_PASCAL__()
    local popup = InfoMessage:new {
        text = _("__PROJECT_NAME_TITLE__"),
    }
    UIManager:show(popup)
end

-- To persist settings, set settings_file (or settings_key) on the plugin, e.g.
--   settings_file = require("datastorage"):getSettingsDir() .. "/__PROJECT_NAME__.lua",
-- PluginLoader removes them when the user deletes the plugin. Implement
-- deletePluginSettings() returning true only if you need custom cleanup.

return __PROJECT_NAME_PASCAL__
