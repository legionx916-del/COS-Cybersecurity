package runtime

func Swarm(input string) string {

	a := Call("llama3", input)
	b := Call("mistral", input)
	c := Call("phi3", input)
	d := Call("codellama", input)

	// pick longest response (simple fusion)
	best := a
	if len(b) > len(best) {
		best = b
	}
	if len(c) > len(best) {
		best = c
	}
	if len(d) > len(best) {
		best = d
	}

	return best
}
