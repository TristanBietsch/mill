-- Run one step once per item, a few at a time, and keep the results in order.
return {
  pipeline = {
    description = "Run one step once per item, a few at a time, and keep the results in order. Shows mode each, concurrency and when.",
    inputs = {
      words = { type = "string", default = "alpha beta gamma delta", description = "Space-separated words, one item each" },
    },
    outputs = {
      shouted = "${{ nodes.shout.items }}",
      many = "${{ nodes.many.items }}",
    },
  },
  nodes = {
    list = { uses = "sh", io = "text", with = { run = [[printf '%s\n' ${{ inputs.words }}]] } },
    shout = { uses = "sh", io = "text", mode = "each", concurrency = 2, with = { run = "tr a-z A-Z" } },
    many = { uses = "map", when = "${{ size(items) >= 3 }}", with = { expr = "${{ item }}!" } },
  },
}
