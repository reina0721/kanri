package digest

type Inputs struct {
	Input  Input
	Report Report
}

func Bind(in Inputs) (check *Verifier, err error) {
	return Register(in.Input, in.Report)
}
