local M = { tests = {}, passed = 0, failed = 0, failures = {} }

function M.test(name, fn)
  M.tests[#M.tests + 1] = { name = name, fn = fn }
end

function M.eq(actual, expected, label)
  if actual ~= expected then
    error(
      string.format("%s: expected %s, got %s", label or "assertion", vim.inspect(expected), vim.inspect(actual)),
      2
    )
  end
end

function M.ok(value, label)
  if not value then
    error(string.format("%s: expected truthy, got %s", label or "assertion", vim.inspect(value)), 2)
  end
end

function M.match(value, pattern, label)
  if type(value) ~= "string" or not value:match(pattern) then
    error(
      string.format(
        "%s: expected %s to match %q",
        label or "assertion",
        vim.inspect(value),
        pattern
      ),
      2
    )
  end
end

function M.contains(value, needle, label)
  if type(value) ~= "string" or not value:find(needle, 1, true) then
    error(
      string.format("%s: expected %s to contain %q", label or "assertion", vim.inspect(value), needle),
      2
    )
  end
end

function M.run()
  print(string.format("Running %d tests...", #M.tests))
  for _, test_case in ipairs(M.tests) do
    local ok, err = xpcall(test_case.fn, debug.traceback)
    if ok then
      M.passed = M.passed + 1
      print("PASS " .. test_case.name)
    else
      M.failed = M.failed + 1
      local failure = string.format("FAIL %s\n%s", test_case.name, tostring(err))
      M.failures[#M.failures + 1] = failure
      print(failure)
    end
  end
  print(string.format("\n%d passed, %d failed", M.passed, M.failed))
  if M.failed > 0 then
    os.exit(1)
  end
  os.exit(0)
end

return M
