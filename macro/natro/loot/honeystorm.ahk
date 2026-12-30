nm_Walk(11, FwdKey)
loop 2 {
	loop 3 {
		nm_Walk(20, LeftKey)
		nm_Walk(3, FwdKey)
		nm_Walk(20, RightKey)
		nm_Walk(3, FwdKey)
	}
	nm_Walk(1.5, FwdKey)
	loop 3 {
		nm_Walk(20, LeftKey)
		nm_Walk(3, BackKey)
		nm_Walk(20, RightKey)
		nm_Walk(3, BackKey)
	}
}
