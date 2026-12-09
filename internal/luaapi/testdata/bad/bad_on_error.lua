-- want: M3004 5:36
-- `route` arrives after 1.0.
return {
  nodes = {
    a = { uses = "sh", on_error = "route" },
  },
}
