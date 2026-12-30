Sleep 3000
send "{" RotLeft "}"
nm_Walk(3, FwdKey, RightKey)
nm_Walk(1, RightKey)
Loop 2 {
	nm_Walk(5, BackKey)
	nm_Walk(1.5, LeftKey)
	nm_Walk(5, FwdKey)
	nm_Walk(1.5, LeftKey)
}
nm_Walk(5, BackKey)
