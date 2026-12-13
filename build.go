package main

// build.go - kis build se bana hai. -ldflags "-X main.BuildTag=..." se set hota hai.
// Screen ke neeche dikhta hai, taaki do builds me farak turant pata chale.

var BuildTag = "dev"

// Version do hisson me: 1.<build number>. Teesra hissa nahi.
var AppVersion = "1.94"

// PROBE_VOUCHER_NO: 1.59 - khaali. Settings ka probe ab data ka sabse naya
// voucher leta hai. Ek fixed number jo uski books me hi na ho, aisa control
// hai jo zinda dikhta hai aur kuch nahi dikhata.
var PROBE_VOUCHER_NO = ""
