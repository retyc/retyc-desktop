package handover

// recorder returns an opener that keeps what the system is asked in opened.
func recorder(opened *[]string) opener {
	return func(args ...string) error {
		*opened = args

		return nil
	}
}

// recorded is what recorder keeps of a launch of which only file exists.
func recorded(id string, _ Launch, file string) []string { return []string{"-b", id, file} }
