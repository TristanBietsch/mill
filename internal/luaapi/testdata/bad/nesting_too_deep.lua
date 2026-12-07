-- want: M2120 7:40
-- 70 nested tables under `with`; the limit is 64 in all.
local t = {}
for i = 1, 70 do t = { t } end
return {
  nodes = {
    a = { uses = "sh", with = { deep = t } },
  },
}
