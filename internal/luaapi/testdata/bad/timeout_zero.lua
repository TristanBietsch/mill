-- want: M3201 5:35
-- A timeout must be above 0.
return {
  nodes = {
    a = { uses = "sh", timeout = "0s" },
  },
}
