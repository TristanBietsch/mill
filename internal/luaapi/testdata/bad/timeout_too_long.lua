-- want: M3004 5:35
-- A timeout is at most 24h.
return {
  nodes = {
    a = { uses = "sh", timeout = "25h" },
  },
}
