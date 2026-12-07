-- want: M3201 5:32
-- `with` is a table of named keys, not a command line.
return {
  nodes = {
    a = { uses = "sh", with = "echo hi" },
  },
}
