Sleep 5000
nm_Walk(4, FwdKey, RightKey)
nm_Walk(1, RightKey)
Loop 3 {
	nm_Walk(6, BackKey)
	nm_Walk(1.25, LeftKey)
	nm_Walk(6, FwdKey)
	nm_Walk(1.25, LeftKey)
}
nm_Walk(6, BackKey)
