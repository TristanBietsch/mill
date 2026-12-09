-- retry forms that keep the default policy's values, but not its Default flag.
return {
  nodes = {
    empty    = { uses = "sh", retry = {} },
    none     = { uses = "sh", retry = { max = 0 } },
    on_list  = { uses = "sh", retry = { on = {} } },
    on_text  = { uses = "sh", retry = { on = "" } },
  },
}
