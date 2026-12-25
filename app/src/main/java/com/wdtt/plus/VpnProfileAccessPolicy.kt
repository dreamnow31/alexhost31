package com.wdtt.plus

/** VPN1 is read-only in the user interface; administrator mode retains full control. */
internal fun canEditVpnProfile(profile: Int, interfaceRole: String): Boolean =
    profile != 0 || interfaceRole != "user"
