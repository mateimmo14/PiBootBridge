package main

// Code generated from the pinned firmware archives; DO NOT EDIT by hand.
// Each map gives the SHA-256 of every file in one archive. PiBootBridge uses
// it to accept the same files from a PiBootBridge volume when the archive
// cannot be downloaded, for example on a Pi with no network.

var firmwareManifests = map[*firmware]map[string]string{
	pi3: {
		"RPI_EFI.fd":                           "22ae2be22e500ef1a6ae00a7fe92b5312afd39133593500bdc18f90e5a4ce9dd",
		"Readme.md":                            "c93f26ac4b95de98950f4f9e477feb97a6dde84c0bf83c565b56106c600f07db",
		"bcm2710-rpi-3-b-plus.dtb":             "d41256bdc25b09dbba0bcdb27592560561d39752ebb09c64e82a449e3271807d",
		"bcm2710-rpi-3-b.dtb":                  "cd922193672e391b6194d6d94e34ffab6fc154205375fcfb362cad191f7f8aae",
		"bcm2710-rpi-cm3.dtb":                  "f799a03b60f9703018eb5bedffb803ccab0fc31e3fecc0e2656e6950f24b36e3",
		"bcm2710-rpi-zero-2-w.dtb":             "ce3ca3176658cddfad2ef6414d858bad61ce5242382eb0755248ea0edfcb0783",
		"bootcode.bin":                         "4245ec23b58158dc3e55f3e065eb4ecc0c0705d76c8db506e9f824941feee32e",
		"config.txt":                           "6d9579e07a17b91bb3bd931b55fbec3237a1f76b83f13ed798b30d869ee4610b",
		"firmware/LICENCE_bin+clm_blob.txt":    "715b11c842179f67a5d4104266e86f5956242489c073a4acf7196ad638275bf1",
		"firmware/LICENSE_txt.txt":             "d50d17b90e3791652d37975b38e79d54ddab7b6ac17b42509e0f57d88263eb50",
		"firmware/Readme.txt":                  "38c025e62e8764c6ed5c2d0e8f97a84e940c1767611747ef0f2d9b6b50fdd876",
		"firmware/brcmfmac43430-sdio.bin":      "ffbb2dbf135a4c22fdb00716088c556ff6b43fcff1503a59c3f2097992b18b96",
		"firmware/brcmfmac43430-sdio.clm_blob": "3ce2e8884dbd37d63ca8bae07bf7ea17c110070f41a87c9832eac57f201e2e5d",
		"firmware/brcmfmac43430-sdio.txt":      "f73a5e2cb93866e172b4d9da48f4f786f2903ae7fa2b739ffc3d4164f62dda2d",
		"firmware/brcmfmac43455-sdio.bin":      "4c07bffa0062c49c1595e821d8716fef5bf0b323b90a8a691b12de60364a79d2",
		"firmware/brcmfmac43455-sdio.clm_blob": "843e14219c80aa3805a8b1255642c9d36e56471e9b7d5a5689b0e3ffbfa9b47f",
		"firmware/brcmfmac43455-sdio.txt":      "dcac2fbe1ab246cd5c3c917a4b3f94ae9694fba3ab0eb45aa17ec7a9d7f432f5",
		"fixup.dat":                            "651632e140c932cba9ed64bb7c8871ec927202b000968009a055171f09ee96ff",
		"start.elf":                            "6a79bc2f28a51be84e1be03d508c1c4aa205e287346ebf30df7a0961054993e8",
	},
	pi4: {
		"RPI_EFI.fd":           "8334d9d3c3fe5341fb9876f2ddf653eca7b260ee2cda669c5446a0dd7f0104c5",
		"Readme.md":            "92f65554f1a34b69c6369cac97ff7144eaddfe914b560fd4a39a576e064537a5",
		"bcm2711-rpi-4-b.dtb":  "74d0fae95850c9d80cce98f529e724427adccf3b9ae6106940ac66eddc0ad4c5",
		"bcm2711-rpi-400.dtb":  "94d7ce695f51576a607ea9e9a683e189752a84fb13ac5c37a2d74ae517fc60a0",
		"bcm2711-rpi-cm4.dtb":  "ca44aba7feeaf41d64fef182dab4fccc284be8ad635a44a66564d9d0189a5adc",
		"config.txt":           "2d9ed5d808cb385d8be8d52c80c67af8b8c0a61830da5f09f721f3e251705e17",
		"firmware/LICENCE.txt": "715b11c842179f67a5d4104266e86f5956242489c073a4acf7196ad638275bf1",
		"firmware/Readme.txt":  "eea0b6611be9f4445fada511e23db9406dd1e18df10fc11b1e2c966abd8f6e38",
		"firmware/brcm/brcmfmac43455-sdio.Raspberry": "ca709be81a78bdb6932936374f39943acbd7af07fae6151011127599a3ce9e3d",
		"firmware/brcm/brcmfmac43455-sdio.bin":       "cf79e8e8727d103a94cd243f1d98770fa29f5da25df251d0d31b3696f3b4ac6a",
		"firmware/brcm/brcmfmac43455-sdio.clm_blob":  "2dbd7d22fc9af0eb560ceab45b19646d211bc7b34a1dd00c6bfac5dd6ba25e8a",
		"firmware/brcm/brcmfmac43455-sdio.txt":       "dcac2fbe1ab246cd5c3c917a4b3f94ae9694fba3ab0eb45aa17ec7a9d7f432f5",
		"fixup4.dat":                                 "5818b069814c7f051d4c9246307dced983bcbdcc6a90d9e5491fc5c68159d077",
		"overlays/miniuart-bt.dtbo":                  "c38c12945f14ac0c71b609a48c94566b3c323a9cfd39d8cb286799e87e14197e",
		"overlays/upstream-pi4.dtbo":                 "2a5c9d8c47cb4679fa3aeb8f009ce71411ddd729e653ff6e3202bc0d5f4ebd79",
		"start4.elf":                                 "6d540ddf77623976ba60de630e9300a5a099f7710e11ee85a7bf076f5931f4bc",
	},
	pi5C1: {
		"RPI_EFI.fd":          "fda5ef5afbfefb519143a06a9f0299517033c8723b75f38c5746bbef2afb6419",
		"bcm2712-rpi-5-b.dtb": "c5432acc8373fa6311e147221b8ba5c8685b957730afac7592c5deac2b27e732",
		"config.txt":          "cf8f011f2c9796192dee7429a868ace60586dad7b48d1655775396bde2e614f8",
	},
	pi5D0: {
		"RPI_EFI.fd":                 "a7302ec5c903cceabe19894a75b2f82290d564eaa59068100dc68219398f22c8",
		"bcm2712-d-rpi-5-b.dtb":      "3c2080e07a903895f816c13831b2f3543c1d7348d0418d6377f3d101fdcfd14f",
		"bcm2712-rpi-5-b.dtb":        "eb301c560a7042a82ed55e2695bbbb3c6117ccffa43451eb63ca9b7ac8836453",
		"bcm2712-rpi-500.dtb":        "e289805cb365101b3ab7c55d5937bf6899fa090e9a44aa8df45489bc34b1512b",
		"bcm2712-rpi-cm5-cm4io.dtb":  "d539460d951a3ea418f4041a38e335f5d478f78b7ebcfece73ce757032d03d3c",
		"bcm2712-rpi-cm5-cm5io.dtb":  "8c622e02c0d72edf275859d4c03c1f639ada7f902bc24e81d73c8462b6be7925",
		"bcm2712-rpi-cm5l-cm4io.dtb": "2ce9e99e2a5524a8216d51be8ae7b993d0b325a01010a6dbd2c58f0a9bf5c09a",
		"bcm2712-rpi-cm5l-cm5io.dtb": "a187fd1336c04349d967d286842c7fea94d8e11db3a8015da3cd2acd08bf5792",
		"bcm2712d0-rpi-5-b.dtb":      "8312625ab0920bc14a6813c71c8a16a2625c666b97208ab4c6815221f1a0a582",
		"config.txt":                 "cf8f011f2c9796192dee7429a868ace60586dad7b48d1655775396bde2e614f8",
		"overlays/bcm2712d0.dtbo":    "b73210c9256ff4b4963365f9acc49c0f7449f17eeddf21355e23dd011da899ec",
	},
}
