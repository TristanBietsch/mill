package a

const codeNotFound = "M1201"

func f(new func(code string) error) error { return new("M3012") }

var notCodes = []string{"M12", "M12345", "m1201", "see M1201 for details"}
