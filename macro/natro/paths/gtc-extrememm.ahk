nm_gotoramp()
Send "{space down}{" RightKey " down}"
Sleep 100
Send "{space up}"
Walk(2)
Send "{" FwdKey " down}"
Walk(1.8)
Send "{" FwdKey " up}"
Walk(30)
send "{" RightKey " up}{space down}"
HyperSleep(300)
send "{space up}"
nm_Walk(4, RightKey)
nm_Walk(5, FwdKey)
nm_Walk(3, RightKey)
send "{space down}"
HyperSleep(300)
send "{space up}"
nm_Walk(6, FwdKey)
nm_Walk(2, LeftKey, FwdKey)
nm_Walk(8, FwdKey)
Send "{" FwdKey " down}{" RightKey " down}"
Walk(11)
send "{space down}{" RightKey " up}"
HyperSleep(200)
send "{space up}"
HyperSleep(1100)
send "{space down}"
HyperSleep(200)
send "{space up}"
Walk(18)
send "{space down}"
HyperSleep(200)
send "{space up}"
Walk(26)
; [2026-12-30/Tabby Macro] FwdKey stays down during the jump: without it the character slid along the ledge and never got on it
Send "{" RightKey " down}"
send "{space down}"
HyperSleep(200)
send "{space up}"
Walk(5)
Send "{" FwdKey " up}"
Walk(11)
Send "{" RightKey " up}"
nm_Walk(1, FwdKey)
Sleep 1000
