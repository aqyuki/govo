package b

import "a"

const (
	Foreign   a.Code = "X" // want "GOV001"
	Inherited              // want "GOV001"
)

func use(c a.Code, s string) {
	_ = a.Code(s)  // want "GOV001"
	_ = a.Alias(s) // want "GOV001"

	_ = string(c) // want "GOV002"

	_ = c == "X" // want "GOV003"

	_ = []a.Code{"X"}              // want "GOV001"
	_ = map[a.Code]int{"X": 1}     // want "GOV001"
	_ = struct{ C a.Code }{C: "X"} // want "GOV001"
	_ = append([]a.Code{}, "X")    // want "GOV001"

	var ch chan a.Code
	ch <- "X" // want "GOV001"

	var p *a.Code
	*p = "X" // want "GOV001"

	_ = func() a.Code { return "X" }() // want "GOV001"

	switch c {
	case "X": // want "GOV003"
	}

	c += "X" // want "GOV003"

	//govo:ignore GOV001 // test exception
	_ = a.Code("X")

	_ = any(c)

	_ = a.NewCode("X")

	take(
		"X", //govo:ignore GOV001 // line scoped exception
	)

	//govo:ignore GOV003 // only the header
	if c == "X" {
		_ = c == "Y" // want "GOV003"
	}

	//govo:ignore GOV001,GOV002 // both conversions
	_ = a.Code(string(c))
	_ = a.Code(string(c)) //govo:ignore GOV001,GOV002 // same line
}

func take(a.Code) {}

func call() { take("X") } // want "GOV001"

func builtins(c a.Code, m map[a.Code]int) {
	delete(m, "X")  // want "GOV001"
	_ = min(c, "X") // want "GOV001"
	_ = max("X", c) // want "GOV001"

	var f a.Flag = true // want "GOV001"
	_ = f

	append := func(c a.Code, other a.Code) {}
	append(c, "X") // want "GOV001"
}

type (
	handler          func(a.Code)
	handlerAlias     = func(a.Code)
	handlerOf[T any] func(...T)
)

// A call converts its arguments whether or not the type of the function has
// a name.
func functionValues(h handler, alias handlerAlias, instance handlerOf[a.Code]) {
	h("X")             // want "GOV001: untyped constant used as protected type Code"
	alias("X")         // want "GOV001: untyped constant used as protected type Code"
	instance("X", "Y") // want "GOV001: untyped constant used as protected type Code" "GOV001: untyped constant used as protected type Code"
	h(a.NewCode("X"))
}

// Calls through a type parameter are not checked.
func typeParameter[F ~func(a.Code)](f F) { f("X") }

func constants(c a.Code) {
	var imported a.Code = a.Raw // want "GOV001"
	_ = imported
	_ = c == a.Raw   // want "GOV003"
	_ = c == (a.Raw) // want "GOV003"

	var n a.Number = min(1, 2) // want "GOV001"
	_ = n
	_ = n == max(1, 2) // want "GOV003"

	// An untyped constant takes the type of a typed one in the same call.
	_ = min(a.Local, "Y")      // want "GOV001: untyped constant used as protected type Code"
	_ = max("Y", "Z", a.Local) // want "GOV001: untyped constant used as protected type Code" "GOV001: untyped constant used as protected type Code"
	_ = min(a.Local, a.Local)

	var typed a.Code = a.Local
	_ = typed

	var s string = a.Raw
	_ = s
	_ = len(s) == len("X")
}

func shifts(n a.Number, u uint) {
	_ = n << 1
	_ = n >> u
	n <<= 2
	n >>= 1
	_ = n + 1 // want "GOV003"
	n++       // want "GOV003"
	n--       // want "GOV003"

	// Scaling is permitted only in a scalar function of the type's file.
	_ = n * 2 // want `GOV003: untyped constant scales protected type Number; use a //govo:scalar function$`
	n /= 2    // want "GOV003: untyped constant scales"

	var amount a.Amount
	_ = amount.Half()

	var i int
	i++
}

func unexported(h a.Holder) {
	_ = a.Hidden() == "X" // want "GOV003"
	_ = a.Holder{H: "X"}  // want "GOV001"
	_ = string(h.H)       // want "GOV002"
	_ = a.Hidden() == h.H
}

func ignoreScope(c a.Code, ch chan a.Code) {
	switch c {
	//govo:ignore GOV003 // only the case expressions
	case "A":
		_ = c == "B" // want "GOV003"
	}

	//govo:ignore GOV003 // only the loop header
L:
	for c == "A" {
		_ = c == "B" // want "GOV003"
		break L
	}

	select {
	//govo:ignore GOV001 // only the communication
	case ch <- "A":
		ch <- "B" // want "GOV001"
	}

	take(
		//govo:ignore GOV001 // want "GOVD001"
		"X", // want "GOV001"
	)

	//govo:ignore GOV003 // want "GOVD001"
}

var afterDangling a.Code = "Z" // want "GOV001"

func untypedExpressions(u uint, x, y int, f, g a.Flag, n, m a.Number) {
	var typedCompare a.Flag = int(1) == int(1) // want "GOV001: untyped constant used as protected type Flag"
	_ = typedCompare
	_ = a.Flag(int(1) == int(1)) // want "GOV001: direct construction"
	_ = a.Flag(x == y)           // want "GOV001: direct construction"
	_ = a.Number(1 << u)         // want "GOV001: direct construction"

	var shifted a.Number = 1 << u // want "GOV001: untyped expression used as protected type Number"
	_ = shifted
	var compared a.Flag = x == y // want "GOV001: untyped expression used as protected type Flag"
	_ = compared
	_ = f == (x == y) // want "GOV003: untyped expression"
	_ = n + (1 << u)  // want "GOV003: untyped expression"

	_ = a.Flag(f)
	_ = n << u
	var i int = 1 << u
	_ = i
	var ok bool = n == m
	_ = ok
	_ = f == !g
}

func numberAndFlag() (a.Number, a.Flag) { return a.First, a.Flag(false) } // want "GOV001: direct construction of protected type Flag"

// The second value of a comma-ok expression is an untyped boolean.
func commaOK(m map[string]int, ch chan int, v any, flags map[string]a.Flag) {
	var f a.Flag

	_, f = m["x"]  // want "GOV001: untyped expression used as protected type Flag"
	_, f = v.(int) // want "GOV001: untyped expression used as protected type Flag"
	_, f = (<-ch)  // want "GOV001: untyped expression used as protected type Flag"

	select {
	case _, f = <-ch: // want "GOV001: untyped expression used as protected type Flag"
	}

	var flag, ok a.Flag = flags["x"] // want "GOV001: untyped expression used as protected type Flag"
	number, ok := m["x"]             // want "GOV001: untyped expression used as protected type Flag"
	_, _, _ = flag, number, ok

	var b bool
	_, b = m["x"]
	var i any
	_, i = m["x"]
	_, found := m["x"]
	_, _ = m["x"]
	_, _, _ = b, i, found

	// The values of a call are typed.
	_, f = numberAndFlag()
	_ = f
}

type S struct{ N a.Number }

func elided() {
	_ = []*S{{N: 1}}               // want "GOV001"
	_ = map[string]*S{"a": {N: 2}} // want "GOV001"
}

func funcLit() {
	//govo:ignore GOV001 // only the argument, not the function literal body
	defer func(n a.Number) {
		var m a.Number = 1 // want "GOV001"
		_ = m + n
	}(2)
}

// One diagnostic per untyped expression, even when go/types gives its
// operands the protected type of the context.
func noDuplicates(u uint, x, y int, n a.Number) {
	var constant a.Number = 1 + 2 // want "GOV001: untyped constant"
	var shifted a.Number = (1 << u) + 1 // want "GOV001: untyped expression"
	var logical a.Flag = x == y && x > 0 // want "GOV001: untyped expression"
	_ = n == 1+2 // want "GOV003: untyped constant"
	_, _, _ = constant, shifted, logical
}

func parenConversion(s string, c a.Code) {
	_ = (a.Code)(s) // want "GOV001"
	_ = (string)(c) // want "GOV002"

	_ = (      // the type name is on the next line
	a.Code)(s) //govo:ignore GOV001 // reported at the type name, not the parenthesis
	_ = (      // the type name is on the next line
	string)(c) //govo:ignore GOV002 // reported at the type name, not the parenthesis
}
