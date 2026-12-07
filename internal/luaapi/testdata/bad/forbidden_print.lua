-- want: M2120 5:3
-- `print` is not in the sandbox; the error points at the indented line.
do
  local x = 1
  print(x)
end
return { nodes = { a = { uses = "sh" } } }
