package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
)

// Набор лежит в самой программе запечатанным, а сервер после входа выдаёт только ключ. Целиком с сервера набор не у всех
// скачивался: в России соединение с зарубежными серверами часто замирает после первых 16 КБ.

// boxVersion — под этим именем на сервере лежит ключ от набора. Новый набор — новый ключ и новое имя.
const boxVersion = "0.23.8"

const boxKey = 32 // столько байт в ключе

var kitBox []byte // пусто: в этой сборке набора нет, он придёт с сервера целиком

func boxCipher(key []byte) (cipher.AEAD, error) {
	c, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(c)
}

func sealKit(kit, key []byte) ([]byte, error) {
	c, err := boxCipher(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, c.NonceSize())
	rand.Read(nonce)
	return c.Seal(nonce, nonce, kit, nil), nil
}

func unsealKit(box, key []byte) ([]byte, error) {
	bad := errors.New("ключ с сервера не подходит к этой версии")
	c, err := boxCipher(key)
	if err != nil || len(box) < c.NonceSize() {
		return nil, bad
	}
	kit, err := c.Open(nil, box[:c.NonceSize()], box[c.NonceSize():], nil)
	if err != nil {
		return nil, bad
	}
	return kit, nil
}

// kit получает набор: ключом от своего или целиком.
func (h *Hub) kit() ([]byte, error) {
	var b []byte
	if err := h.post("kit", nil, &b); err != nil || len(kitBox) == 0 {
		return b, err
	}
	return unsealKit(kitBox, b)
}
