Sleep 4000
nm_Walk(1, BackKey)
nm_Walk(4.5, BackKey, LeftKey)
nm_Walk(1, LeftKey)
Loop 3 {
	nm_Walk(6, FwdKey)
	nm_Walk(1.25, RightKey)
	nm_Walk(6, BackKey)
	nm_Walk(1.25, RightKey)
}
nm_Walk(6, FwdKey)
