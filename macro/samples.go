//go:build kit

package main

// Образцы знаков, собраны со снимков игры: SAMPLES=samples.go go test -tags kit -run TestReadNumber
var samples = []sample{
	{'/', 0.328, "aaaablvwaaaaesulaaaalysdaaabqxoaaaaiwrfaaaboxmcaaahwseaaabkxmaaaajsvhaaaaqyobaaadrxiaaaaovsdaaaa"},
	{'0', 0.649, "abjxylbabrzxxzschzxcbvzkpzpaakztwzjaahzwxzhaagzxxzhaagzxvzjaahzwpzpaalztgzxdbvzjbqzxxzscabjxykba"},
	{'1', 0.590, "achuymaaiwzzymaahsvyymaaaaeuymaaaaeuymaaaaeuymaaaaeuymaaaaeuymaaaaeuymaaaafvynbauyyzzzyuvzzzzzyv"},
	{'2', 0.645, "bhtzueaapyxwyykakpdaoyxdaaaadwzeaaaafwyeaaaapyrbaaahwygaaaevznbaafvzqcaaduzweaaatzzzxwwswzzzzzzu"},
	{'3', 0.654, "aerzwkaahyxxyzubcpfagyzjaaaaduzkaacflxufaajyzxhaaahtwypbaaaadvznaaaaanzshsdaeuzqqzxxyzwfaguzwlba"},
	{'4', 0.707, "aaaizzpaaabuzzpaaaiywzpaacsvnypaamykjzpabvwdjzpakynbkzpatzvquzwnwzzzzzzueeeemzqeaaaajzpaaaaajzpa"},
	{'5', 0.645, "cvzzzzzhdwzyyyxhdxyfaaaadxxdaaaadyykkfaadyzzzyrcbhggkxznaaaabrztaaaaaqztkpdahxznrzyyyzsbbhtzwjba"},
	{'6', 0.654, "abgtytgbanyyxyygixxjbflbpzoaaaaaszkcgebavynuywncvzyonxykuzlaamyuqzlaakywlztdbszobqzyxzvdabjwyoda"},
	{'7', 0.619, "zzzzzzzxxxxxxzzuaaaafvxgaaaaoynaaaaewvdaaaaoymaaaabvygaaaafwweaaaaoyscaaaatzpbaaaavzmaaaaawzkaaa"},
	{'8', 0.645, "aclwxocadtzxvzvcizvaboyjizuabjykgwyoetweajyzyyjabmxsyzudkyobevysuxgaahzxtyoabjzwgxzwuzyjadoxypdb"},
	{'9', 0.634, "abqyvhaadwyxxzparzobevyjxzfaamzrxzgaalzvszqggtzweuzzwvzvaclofjzuaaaaaozpbjcakyxflyxxyzmaaivzseaa"},
}
