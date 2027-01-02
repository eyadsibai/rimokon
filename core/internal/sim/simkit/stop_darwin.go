package simkit

// stopped can't tell on a Mac, which has no /proc: nobody waits there.
func stopped(int) bool { return true }
