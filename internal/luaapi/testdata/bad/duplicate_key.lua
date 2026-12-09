-- want: M2120 6:5
-- Lua keeps only the second `a`; mill refuses the file.
return {
  nodes = {
    a = { uses = "sh" },
    a = { uses = "sh", with = { run = "echo" } },
  },
}
