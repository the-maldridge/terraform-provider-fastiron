package client

import (
	"crypto/md5"
	"crypto/subtle"
	"strings"
)

// The super-user enable password, as recorded on icx00's console:
// "enable super-user-password 8 <md5-crypt hash>" sets it (a plain
// password works too), "no enable super-user-password" removes it, and
// the running config prints only "enable super-user-password .....",
// so the hash cannot be read back.
const enableSuperUser = "enable super-user-password"

// ParseRunningConfigEnablePassword reports whether a super-user enable
// password is set.
func ParseRunningConfigEnablePassword(output string) (bool, error) {
	for _, line := range rootLines(output) {
		switch {
		case strings.HasPrefix(line, enableSuperUser+" "):
			return true, nil
		case strings.HasPrefix(enableSuperUser, line) && strings.HasPrefix(line, "enable s"):
			return false, halfRead(line)
		}
	}
	return false, nil
}

// BuildEnablePasswordConfig returns the line that sets the super-user
// enable password to hash, an MD5-crypt hash.
func BuildEnablePasswordConfig(hash string) string {
	return enableSuperUser + " 8 " + hash
}

// BuildEnablePasswordDelete returns the line that removes it.
func BuildEnablePasswordDelete() string {
	return "no " + enableSuperUser
}

// MD5CryptMatches reports whether password hashes to hash, an MD5-crypt
// ("$1$salt$...") hash such as `openssl passwd -1` makes.
func MD5CryptMatches(password, hash string) bool {
	if !PasswordHashRe.MatchString(hash) {
		return false
	}
	salt := strings.SplitN(hash, "$", 4)[2]
	return subtle.ConstantTimeCompare([]byte(MD5Crypt(password, salt)), []byte(hash)) == 1
}

// MD5Crypt is the FreeBSD MD5-crypt of password with salt (at most 8
// characters are used).
func MD5Crypt(password, salt string) string {
	const magic = "$1$"
	if len(salt) > 8 {
		salt = salt[:8]
	}
	pw, s := []byte(password), []byte(salt)

	alt := md5.New()
	alt.Write(pw)
	alt.Write(s)
	alt.Write(pw)
	altSum := alt.Sum(nil)

	ctx := md5.New()
	ctx.Write(pw)
	ctx.Write([]byte(magic))
	ctx.Write(s)
	for n := len(pw); n > 0; n -= 16 {
		ctx.Write(altSum[:min(n, 16)])
	}
	for n := len(pw); n > 0; n >>= 1 {
		if n&1 != 0 {
			ctx.Write([]byte{0})
		} else {
			ctx.Write(pw[:1])
		}
	}
	sum := ctx.Sum(nil)

	for i := 0; i < 1000; i++ {
		h := md5.New()
		if i&1 != 0 {
			h.Write(pw)
		} else {
			h.Write(sum)
		}
		if i%3 != 0 {
			h.Write(s)
		}
		if i%7 != 0 {
			h.Write(pw)
		}
		if i&1 != 0 {
			h.Write(sum)
		} else {
			h.Write(pw)
		}
		sum = h.Sum(nil)
	}

	const itoa64 = "./0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	var out strings.Builder
	out.WriteString(magic + salt + "$")
	enc := func(v uint32, n int) {
		for ; n > 0; n-- {
			out.WriteByte(itoa64[v&0x3f])
			v >>= 6
		}
	}
	for _, t := range [][3]int{{0, 6, 12}, {1, 7, 13}, {2, 8, 14}, {3, 9, 15}, {4, 10, 5}} {
		enc(uint32(sum[t[0]])<<16|uint32(sum[t[1]])<<8|uint32(sum[t[2]]), 4)
	}
	enc(uint32(sum[11]), 2)
	return out.String()
}
