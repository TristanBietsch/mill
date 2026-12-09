-- want: M2120 5:40
-- Byte 255 is not valid UTF-8.
return {
  nodes = {
    a = { uses = "sh", with = { run = "\255" } },
  },
}
