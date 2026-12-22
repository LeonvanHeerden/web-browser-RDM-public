package main

// keyFileDPAPIPrefix marks an encryption key file protected with Windows DPAPI in machine
// scope (ENCRYPTION_KEY_DPAPI=1). Plain key files (hex or text) are still read.
const keyFileDPAPIPrefix = "WRMDPAPI1\n"
