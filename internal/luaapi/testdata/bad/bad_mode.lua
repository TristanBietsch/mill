-- want: M3201 5:32
-- `stream` is not a mode in this version.
return {
  nodes = {
    a = { uses = "sh", mode = "stream" },
  },
}
