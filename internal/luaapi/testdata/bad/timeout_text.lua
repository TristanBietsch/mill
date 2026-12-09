-- want: M3004 5:35
-- `abc` is not a duration.
return {
  nodes = {
    a = { uses = "sh", timeout = "abc" },
  },
}
