package service

// Hold the initial SSE events until a retry would actually duplicate output.
// The stream parser has already handled errors and counted the attempt's usage.
type anthropicFailoverPreamble struct {
	lines []string
	bytes int
}

func (p *anthropicFailoverPreamble) hold(kind string, headers []string, data string, limit int, write func(string)) bool {
	if kind == "message_start" || kind == "content_block_start" {
		for _, line := range headers {
			p.bytes += len(line) + 1
		}
		p.bytes += len(data) + 2
		if p.bytes <= limit {
			p.lines = append(p.lines, headers...)
			p.lines = append(p.lines, data, "")
			return true
		}
	}
	for _, line := range p.lines {
		write(line)
	}
	p.lines = nil
	return false
}
