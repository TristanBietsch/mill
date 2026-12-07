--[[ Node IDs that are not Lua identifiers, long strings with CEL,
     and comments in every spot. ]]
return { -- the spec
  pipeline = { -- settings
    outputs = { summary = "${{ nodes['keep-big'].item }}" }, -- CEL in a plain string
  },
  nodes = {
    ["keep-big"] = { -- an ID with a dash needs brackets
      uses = "agent", --[[ an inline block comment ]] model = "opus",
      with = { prompt = [[
Summarize ${{ inputs.text }} in ${{ inputs.words }} words.]] },
    },
    ["fan.out"] = {
      uses = "agent",
      with = { prompt = [==[Keep ]] and ${{ item.body }} as written.]==] }, -- level-2 long bracket
    },
  }, -- end nodes
} -- end spec
