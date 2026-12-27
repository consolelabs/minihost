package found

import (
	"net"
	"slices"
	"strings"
)

// makers holds first halves of hardware addresses, from the public IEEE list.
// shortcut: at most 12 for each maker, take the full list when too many things have no maker.
const makers = `
AVM:f0b014 e00855 d424dd c80e14 b0f208 989bcb 5c4979 444e6d 3810d5 2c91ab 1ced6f 04b4fe;Amazon:fce9d8 f04f7c dc54d7 b47c9c a002dc 842859 74d423 6854fd 48b423 40a2db 20a171 1009f9;Apple:fcfc48 e88152 d06544 b89047 a4d931 90812a 7c5049 64d2c4 50bc96 389cb2 20fa85 0cbc9f;Arcadyan:fc3da5 e475dc d463fe c0d7aa acdf9f a0b549 88252c 7c4fb5 64cc22 507e5d 44fe3b 1883bf
ASUS:fcc233 e0cb4e c86000 a036bc 708bcd 50ebf6 38d547 2c4d54 14dae9 086266 002618 001bfc;ASRock:d05099 bc5ff4 a8a159 9c6b00 7085c2 002522;Brother:b42200 94ddf8 3c2af4 30055c 008077 001ba9;Buffalo:f0f84a d42c46 c43cea b0c745 8857ee 84afec 68e1dc 58278c 4ce676 18ece7 106f3f 004026
Canon:f8a26d f80d60 f4a997 f48139 dcc2c9 d8492f 9c32ce 888717 84ba3b 74bfc0 7438b7 6cf2d8;D-Link:fc7516 e8cc18 c8be19 bc2228 a42a95 84c9b2 6c7220 48ee0c 283b82 14d64d 00ad24 001e58;Dell:f8db88 e8b265 d481d7 c45ab1 b04f13 90b11c 74e6e2 588a5a 381428 204747 141877 0024e8;DrayTek:1449bc 00507f 001daa
eero:fc3fa6 ec7427 d0167c c4a816 acec85 9c0b05 7c49cf 7093c1 649714 4c0143 303a4a 20becd;Epson:f8d027 f82551 e0bb9e dccd2f b0e892 ac1826 a4ee57 a4d73c 9caed3 6855d4 64eb8c 64c6d2;Espressif:fcf5c4 e86bea d8132a c4dd57 acd074 9c9c1f 84f3eb 70041d 5443b2 409151 30c922 244cab;Gigabyte:fcaa14 d85ed3 94de80 74d435 6cf049 408d5c 1c1b0d 10ffe0 0020ed 001d7d 0016e6 0013f3
Google:f88fca f0ef86 dce55b ccf411 b0e4d5 9c4f5f 900cc8 703acb 546009 3c3174 28bd89 201f3b;HP:f80dac e073e7 d0ad08 c01803 bc0ff3 b0227a 846993 7c5758 6c02e0 5c60ba 489ebd 3822e2;Hikvision:fc9ffd e0df13 d4e853 bcbac2 accb51 98f112 8ce748 743fc2 5803fb 4cbd8f 40acbf 244845;Huawei:fcf738 ec388f d4d51b c0f9b0 ac6089 944788 806933 68e209 54606d 3cf808 2841c6 14230a
Intel:fcf8ae e884a5 d43b04 b8b81e a0e70b 8cb87e 74e5f9 60f262 4c5f70 34cff6 185e0f 00e18c;LG:f8a9d0 dc0b34 c4438f acf6f7 a04f85 88365f 74a722 64899a 583f54 388c50 2c598a 0c4885;Linksys:c8d719 c0c1c0 687f74 48f8b3 00259c 00226b 001ee5 001c10 0018f8 0016b6 001310 000f66;MikroTik:e48d8c dc2c6e d4ca6d d401c3 cc2de0 c4ad34 b869f4 789a18 744d28 6c3b6b 64d154 4c5e0c
Nabu Casa:20f83b;Netgear:f87394 dcef09 c03f0e a06391 9c3dcf 803773 506a03 3c3786 28c68e 1459c0 08028e 001f33;Nintendo:ecc40d dccd18 cc5b31 a4c0e1 9458cb 7820a5 606bff 50236d 2c10c1 002709 002331 001f32;NVIDIA:48b02d 3c6d66 00044b
Philips Hue:ecb5fa 001788;Proxmox (virtual):bc2411;QNAP:e843b6 245ebe;Raspberry Pi:e45f01 dca632 d83add b827eb 2ccf67 28cdc1
Roku:dc3a5e d4e22f cc6da0 bcd7d4 b83e59 b0a737 ac3a7a 9cf1d4 88dea9 7c67ab 20efbd 080581;Sagemcom:f8ab05 e4c0e2 d01bf4 b8d94d a42249 943c96 8020da 681590 48d24f 38e1f4 2ce412 100645;Samsung:fcf136 e4ece8 d004b0 bc5274 a4c69a 908175 7c2302 641cb0 4cc95e 342d0d 18ab1d 083d88;Sonos:f0f6c1 c43875 b8e937 949f3e 804af2 7828ca 74ca60 5caafd 542a1b 48a6b8 38420b 347e5c
Sony:fcf152 d8d43c bc3329 9c37cb 8099e7 5cb524 40b837 307512 1c7b21 00e421 00219e 001a80;Supermicro:ac1f6b 905a08 7cc255 3cecef 0cc47a 003048 002590;Synology:9009d0 001132;TCL:d814df cca12b c07982 5c36b8 4887b8 3c591e 382656 345180 2ce032 08c3b3
Tenda:e865d4 d83214 cc2d21 c83a35 b83a08 b40f3b b0dfc1 58d9d5 502b73 500ff5 0840f3 0495e6;TP-Link:fcd733 ec086b d4016d bcd177 a0f3c1 882593 743989 6032b1 5091e3 388345 203626 1027f5;Ubiquiti:fcecda f492bf e43883 dc9fdb d021f9 ac8ba9 942a6f 788a20 74acb9 70a741 687251 44d9e7;Vizio:e838a0 cc95d7 c41cff a48d3b a06a44 3c9bd6 2c641f 14c67d 0c8b7d 00bd3e 006b9e 00199d
Western Digital:0090a9 0014ee 0000c0;Xiaomi:fcd908 f06c5d e06267 c40bcb a89ced 98fae3 80ad16 743822 640980 4c6371 341cf0 18f0e4;ZTE:fcfa21 ec8a4c dc3642 cc7b35 b49842 98f537 8c68c8 709f2d 54ded3 4413d0 30b930 1879fd;Zyxel:fcf528 f08756 e4186b d41ad1 bccf4f b0b2dc 8c5973 78c57d 5ce28c 54833a 4c9eff 1c740d`

// maker is a guess: who made the network chip mostly made the box. An address that
// the thing made up, as phones do, has no maker.
func maker(mac string) string {
	for _, l := range strings.FieldsFunc(makers, func(r rune) bool { return r == ';' || r == '\n' }) {
		name, list, _ := strings.Cut(l, ":")
		if !private(mac) && slices.Contains(strings.Fields(list), strings.ReplaceAll(mac[:8], ":", "")) {
			return name
		}
	}
	return ""
}

func private(mac string) bool { return strings.ContainsRune("2367abef", rune(mac[1])) }

// forgetMadeUp takes out the IDs that earlier versions made from a made up address.
func forgetMadeUp(seen map[string]Seen) {
	fake := func(s string) bool { _, err := net.ParseMAC(s); return err == nil && private(s) }
	for k, v := range seen {
		if k == masked || fake(k) && fake(strings.TrimSuffix(strings.TrimPrefix(v.ID, "machine:"), "-2")) {
			delete(seen, k)
		} else if fake(strings.TrimSuffix(strings.TrimPrefix(v.ID, "machine:"), "-2")) {
			v.ID = "machine:" + k
			seen[k] = v
		}
	}
}
