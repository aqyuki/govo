package a

//govo:protect
type Label string // want Label:"&{}"

//govo:protect
type Size int // want Size:"&{}"

//govo:protect
type Ratio float64 // want Ratio:"&{}"

// A const declaration in the type declaration file may construct the type
// explicitly or implicitly, whatever the type of the constant.
const (
	labelBase    Label = "base"
	labelJoined  Label = "a" + "b"
	labelSpelled       = labelBase + Label("-x")
	labelDerived       = labelBase + "-x"
	labelLen           = len(Label("abc"))
	labelIsBase        = labelBase == "base"

	sizeBase    Size = 10
	sizeNext         = sizeBase + 1
	sizeDoubled      = sizeBase * 2
	sizeDivided      = 100 / sizeBase
	sizeCapped       = min(sizeBase, 5)

	ratioHalf  Ratio = 0.5
	ratioPoint       = complex(ratioHalf, 1)
)

// Extraction still needs a converter.
const labelRaw = string(labelBase) // want "GOV002: direct extraction from protected type Label"

// Only the types declared in the file may be constructed.
const (
	codeDerived = Local + "x"      // want "GOV001: protected constant codeDerived declared outside its type file" "GOV003: untyped constant used as protected type Code"
	codeScaled  = Second * 2       // want "GOV001: protected constant codeScaled declared outside its type file" "GOV003: untyped constant scales protected type Number"
	codeLen     = len(Code("abc")) // want "GOV001: direct construction of protected type Code"
	codeIsLocal = Local == "X"     // want "GOV003: untyped constant used as protected type Code"
	codeFirst   = min(Local, "x")  // want "GOV001: protected constant codeFirst declared outside its type file" "GOV001: untyped constant used as protected type Code"
)

// A var declaration is not trusted.
var (
	labelVar = labelBase + "-x" // want "GOV003: untyped constant used as protected type Label"
	sizeVar  = sizeBase * 2     // want "GOV003: untyped constant scales protected type Size"

	sizeVarCapped = min(sizeBase, 5)      // want "GOV001: untyped constant used as protected type Size"
	ratioVarPoint = complex(1, ratioHalf) // want "GOV001: untyped constant used as protected type Ratio"
)

func localConstants() {
	const local = labelBase + "-local"

	_ = local + "-x" // want "GOV003: untyped constant used as protected type Label"
}
