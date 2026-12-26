package com.wdtt.plus

import android.content.Context
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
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
        store.activeProfile.first { it == 0 }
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
            store.interfaceRole.first { it == "admin" }
            store.saveActiveProfile(0)
            store.activeProfile.first { it == 0 }
            store.saveManualTunnelConnection(
                peer = "admin-write.example",
                password = "admin-password",
                manualPortsEnabled = true,
                serverDtlsPort = 56020,
                serverWgPort = 56021,
                listenPort = 9020,
            )
            assertEquals(
                "admin-write.example",
                awaitTunnelSnapshot(store) { it.peer == "admin-write.example" }.peer,
            )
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
        store.activeProfile.first { it == 0 }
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
        store.activeProfile.first { it == 0 }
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
        store.activeProfile.first { it == 0 }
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
        store.activeProfile.first { it == 0 }
        val original = store.tunnelProfileSnapshot(0)
        try {
            // Prepare the link while acting as administrator, then verify the
            // transaction rechecks the role at the moment it materializes it.
            store.saveInterfaceRole("admin")
            store.saveWdttLink(link)
            store.saveWdttLinkMode(true)
            store.interfaceRole.first { it == "admin" }
            store.activeProfile.first { it == 0 }
            val before = awaitTunnelSnapshot(store) { it.linkMode && it.link == link }

            store.saveInterfaceRole("user")
            store.interfaceRole.first { it == "user" }
            assertEquals(null, store.materializeActiveLinkProfile())
            assertEquals(before, awaitTunnelSnapshot(store) { it == before })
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
    private suspend fun awaitTunnelSnapshot(
        store: SettingsStore,
        predicate: (TunnelProfileSnapshot) -> Boolean,
    ): TunnelProfileSnapshot = withTimeout(5_000) {
        var snapshot = store.tunnelProfileSnapshot(0)
        while (!predicate(snapshot)) {
            delay(25)
            snapshot = store.tunnelProfileSnapshot(0)
        }
        snapshot
    }

}
