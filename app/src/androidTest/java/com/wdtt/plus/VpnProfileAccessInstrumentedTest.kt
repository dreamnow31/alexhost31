package com.wdtt.plus

import android.content.Context
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class VpnProfileAccessInstrumentedTest {
    @Test
    fun selectedProfilePersistsAcrossSettingsStoreInstances() = runBlocking {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val store = SettingsStore(context)
        val previous = store.activeProfile.first()
        try {
            store.saveActiveProfile(2)
            assertEquals(2, SettingsStore(context).activeProfile.first())
        } finally {
            store.saveActiveProfile(previous)
        }
    }

    @Test
    fun userRoleCannotRenameVpn1ButAdministratorCan() = runBlocking {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val store = SettingsStore(context)
        val previousRole = store.interfaceRole.first()
        val previousNames = store.profileNames.first()
        try {
            store.saveInterfaceRole("user")
            store.saveProfileName(0, "Пользовательское имя")
            assertEquals(previousNames[0], store.profileNames.first()[0])

            store.saveProfileName(1, "Профиль пользователя")
            assertEquals("Профиль пользователя", store.profileNames.first()[1])

            store.saveInterfaceRole("admin")
            store.saveProfileName(0, "VPN1 администратора")
            assertEquals("VPN1 администратора", store.profileNames.first()[0])
        } finally {
            store.saveInterfaceRole("admin")
            store.saveProfileName(0, previousNames[0])
            store.saveProfileName(1, previousNames[1])
            store.saveInterfaceRole(previousRole.takeIf { it == "user" || it == "admin" } ?: "admin")
        }
    }

    @Test
    fun userRoleCannotChangeVpn1TunnelParametersButAdministratorCan() = runBlocking {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val store = SettingsStore(context)
        val previousRole = store.interfaceRole.first()
        val previousActiveProfile = store.activeProfile.first()
        store.saveActiveProfile(0)
        val before = store.tunnelProfileSnapshot(0)
        try {
            store.saveInterfaceRole("user")
            store.saveManualTunnelConnection(
                peer = "user-mode-must-not-write.example",
                password = "blocked-password",
                manualPortsEnabled = true,
                serverDtlsPort = 56010,
                serverWgPort = 56011,
                listenPort = 9010,
            )
            store.saveTransportExperiment("tcp", 0)
            store.saveConnectionSni("blocked.example", 0)
            store.saveTunnelOptionsBeforeStart(
                profileIndex = 0,
                peer = "launch-options-must-not-write.example",
                preserveManagedConnection = false,
                vkHashes = "blockedHash123",
                secondaryVkHash = "blockedSecondary123",
                workersPerHash = 24,
                protocol = "tcp",
                listenPort = 9040,
                sni = "blocked-launch.example",
                noDns = true,
                captchaMode = "blocked-captcha",
                captchaSolveMethod = "blocked-solver",
            )
            assertEquals(before, store.tunnelProfileSnapshot(0))

            store.saveInterfaceRole("admin")
            assertEquals("admin", store.interfaceRole.first())
            store.saveActiveProfile(0)
            assertEquals(0, store.activeProfile.first())
            store.saveManualTunnelConnection(
                peer = "admin-write.example",
                password = "admin-password",
                manualPortsEnabled = true,
                serverDtlsPort = 56020,
                serverWgPort = 56021,
                listenPort = 9020,
            )
            assertEquals("admin-write.example", store.tunnelProfileSnapshot(0).peer)
        } finally {
            store.saveInterfaceRole("admin")
            store.saveManualTunnelConnection(
                peer = before.peer,
                password = before.connectionPassword,
                manualPortsEnabled = before.manualPortsEnabled,
                serverDtlsPort = before.serverDtlsPort,
                serverWgPort = before.serverWgPort,
                listenPort = before.listenPort,
            )
            store.saveInterfaceRole(previousRole.takeIf { it == "user" || it == "admin" } ?: "admin")
            store.saveActiveProfile(previousActiveProfile)
        }
    }

    @Test
    fun userRoleCannotReplaceVpn1ThroughWdttLinkWriters() = runBlocking {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val store = SettingsStore(context)
        val previousRole = store.interfaceRole.first()
        val previousActiveProfile = store.activeProfile.first()
        store.saveActiveProfile(0)
        val before = store.tunnelProfileSnapshot(0)
        val link = "wdtt://example.com:56000:56001:9000:secure-password:validHash123"
        try {
            store.saveInterfaceRole("user")
            store.saveWdttLink(link)
            store.saveWdttLinkMode(true)
            val plan = WdttDeepLinkApplyPlan(
                link = link,
                targetProfile = 0,
                requiresConfirmation = true,
                storeAsLink = true,
            )
            assertEquals(null, store.applyWdttDeepLink(plan))
            assertEquals(before, store.tunnelProfileSnapshot(0))
        } finally {
            store.saveInterfaceRole("admin")
            store.saveWdttLink(before.link)
            store.saveWdttLinkMode(before.linkMode)
            store.saveInterfaceRole(previousRole.takeIf { it == "user" || it == "admin" } ?: "admin")
            store.saveActiveProfile(previousActiveProfile)
        }
    }

    @Test
    fun userRoleCannotChangeVpn1CaptchaOrRoutingPreferences() = runBlocking {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val store = SettingsStore(context)
        val previousRole = store.interfaceRole.first()
        val previousActiveProfile = store.activeProfile.first()
        store.saveActiveProfile(0)
        val before = store.tunnelProfileSnapshot(0)
        val previousWbvSolveMethod = store.captchaWbvSolveMethod.first()
        val previousTeamsEnabled = store.teamsEnabledForProfile(0).first()
        val routingBefore = store.exportVpnRoutingSettings(0)
        try {
            store.saveInterfaceRole("user")
            store.saveCaptchaMode("auto")
            store.saveCaptchaSolveMethod("blocked-solver")
            store.saveWbvCaptchaSolveMethod("blocked-webview-solver")
            store.saveIsWhitelist(true, 0)
            store.saveTeamsEnabled(!previousTeamsEnabled, 0)
            assertEquals(previousTeamsEnabled, store.teamsEnabledForProfile(0).first())
            assertEquals(previousWbvSolveMethod, store.captchaWbvSolveMethod.first())
            assertEquals(before, store.tunnelProfileSnapshot(0))
            assertEquals(routingBefore, store.exportVpnRoutingSettings(0))
        } finally {
            store.saveInterfaceRole("admin")
            store.saveCaptchaMode(before.captchaMode)
            store.saveCaptchaSolveMethod(before.captchaSolveMethod)
            store.saveWbvCaptchaSolveMethod(previousWbvSolveMethod)
            store.saveTeamsEnabled(previousTeamsEnabled, 0)
            store.importVpnRoutingSettings(routingBefore, 0)
            store.saveInterfaceRole(previousRole.takeIf { it == "user" || it == "admin" } ?: "admin")
            store.saveActiveProfile(previousActiveProfile)
        }
    }

    @Test
    fun userRoleCannotImportServerConnectionIntoVpn1() = runBlocking {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val store = SettingsStore(context)
        val previousRole = store.interfaceRole.first()
        val previousActiveProfile = store.activeProfile.first()
        store.saveActiveProfile(0)
        val before = store.tunnelProfileSnapshot(0)
        try {
            store.saveInterfaceRole("user")
            val failure = runCatching {
                store.applyImportedServerConnection(
                    profileIndex = 0,
                    host = "imported-vpn1.example",
                    connectionPassword = "blocked-import-password",
                    dtlsPort = 56000,
                    wgPort = 56001,
                    ownerProfile = ServerAdminProfileInfo(),
                )
            }.exceptionOrNull()

            assertTrue(failure is IllegalStateException)
            assertEquals(before, store.tunnelProfileSnapshot(0))
        } finally {
            store.saveInterfaceRole("admin")
            store.saveInterfaceRole(previousRole.takeIf { it == "user" || it == "admin" } ?: "admin")
            store.saveActiveProfile(previousActiveProfile)
        }
    }

    @Test
    fun userRoleCannotMaterializeVpn1WdttLinkIntoEditableTunnelFields() = runBlocking {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val store = SettingsStore(context)
        val previousRole = store.interfaceRole.first()
        val previousActiveProfile = store.activeProfile.first()
        val link = "wdtt://example.com:56000:56001:9000:secure-password:validHash123"
        store.saveActiveProfile(0)
        val original = store.tunnelProfileSnapshot(0)
        try {
            // Prepare the link while acting as administrator, then verify the
            // transaction rechecks the role at the moment it materializes it.
            store.saveInterfaceRole("admin")
            store.saveWdttLink(link)
            store.saveWdttLinkMode(true)
            assertEquals("admin", store.interfaceRole.first())
            assertEquals(0, store.activeProfile.first())
            assertTrue(store.tunnelProfileSnapshot(0).linkMode)
            val before = store.tunnelProfileSnapshot(0)

            store.saveInterfaceRole("user")
            assertEquals("user", store.interfaceRole.first())
            assertEquals(null, store.materializeActiveLinkProfile())
            assertEquals(before, store.tunnelProfileSnapshot(0))
        } finally {
            store.saveInterfaceRole("admin")
            store.saveWdttLink(original.link)
            store.saveWdttLinkMode(original.linkMode)
            store.saveInterfaceRole(previousRole.takeIf { it == "user" || it == "admin" } ?: "admin")
            store.saveActiveProfile(previousActiveProfile)
        }
    }

    @Test
    fun accessPolicyProtectsOnlyVpn1ForUserRole() {
        assertFalse(canEditVpnProfile(0, "user"))
        assertTrue(canEditVpnProfile(1, "user"))
        assertTrue(canEditVpnProfile(2, "user"))
        assertTrue(canEditVpnProfile(0, "admin"))
    }
}
