--[[--
__PROJECT_NAME_TITLE__ — user patch for KOReader.

User patches are loaded from the "patches" directory inside the KOReader data
directory. The leading digit before the first "-" selects when a patch runs:

    0  on startup, only after an update (early_once)
    1  on startup (early)
    2  after setup, UIManager is ready (late)
    8  before exit
    9  on exit

Within a priority, patches run in natural-sort order (e.g. 1-... before 10-...).
Patch errors are logged, and patches can be disabled from KOReader's
"Patch management" menu (or by renaming them to *.lua.disabled).
--]]

-- Example: wrap an existing method while keeping the original implementation.
--
-- local SomeModule = require("some/module")
-- local original = SomeModule.someMethod
-- SomeModule.someMethod = function(self, ...)
--     -- do something before
--     local result = original(self, ...)
--     -- do something after
--     return result
-- end
--
-- userpatch.lua also provides helpers for patching internals:
--   userpatch.getUpValue(function, name)
--   userpatch.replaceUpValue(function, index, replacement)
--   userpatch.registerPatchPluginFunc(pluginName, patchFunc)
