-- want: M3201 5:35
-- `abc` is not a duration.
return {
  nodes = {
    a = { uses = "sh", timeout = "abc" },
  },
}
