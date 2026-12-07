-- Inputs with and without defaults, and a nested default table.
return {
  pipeline = {
    description = "Inputs of every shape.",
    inputs = {
      repo   = { type = "string", description = "Where the code lives", default = "~/code/app" },
      issue  = { type = "object" },
      limits = { type = "object", default = { max = 5, labels = { "bug", "agent" }, nested = { deep = true } } },
      empty  = {},
    },
    outputs = { repo = "${{ inputs.repo }}" },
  },
  nodes = {
    show = { uses = "sh", with = { run = "echo ${{ inputs.repo }}" } },
  },
}
