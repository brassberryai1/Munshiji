package main

import "sync/atomic"

// dataGen: har naye sync par badhta hai, taaki search purana index na dikhaye.
// Console build me bhi chahiye, isliye alag file me.
var dataGen atomic.Int64
