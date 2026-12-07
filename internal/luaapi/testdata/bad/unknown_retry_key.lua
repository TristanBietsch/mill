-- want: M3001 5:43
-- `keep_workspace` is not a retry key in this version.
return {
  nodes = {
    a = { uses = "sh", retry = { max = 1, keep_workspace = true } },
  },
}
