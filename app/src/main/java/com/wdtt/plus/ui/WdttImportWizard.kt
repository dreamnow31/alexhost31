package com.wdtt.plus.ui

import android.app.Activity
import android.app.DatePickerDialog
import android.content.ClipData
import android.content.ClipDescription
import android.content.ClipboardManager
import android.content.Context
import android.content.ContextWrapper
import android.net.Uri
import android.provider.OpenableColumns
import android.os.Build
import android.os.PersistableBundle
import android.view.WindowManager
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.wdtt.plus.account.AccountApiException
import com.wdtt.plus.account.WdttImportAccountResult
import com.wdtt.plus.account.WdttImportApi
import com.wdtt.plus.account.WdttImportPlan
import com.wdtt.plus.account.WdttImportPreview
import com.wdtt.plus.account.WdttImportPreviewUser
import com.wdtt.plus.account.WdttImportUserOverride
import com.wdtt.plus.account.WdttOfflineBackupDecryptor
import com.wdtt.plus.account.readBoundedWdttOfflineDocument
import com.wdtt.plus.account.filterWdttOfflinePreviewClients
import com.wdtt.plus.account.isWdttOfflinePreviewClientSelectable
import com.wdtt.plus.account.WdttOfflineBackupPreviewBuilder
import com.wdtt.plus.account.WdttOfflineImportRecord
import com.wdtt.plus.account.WdttIdentityKey
import com.wdtt.plus.account.stableWdttOfflineSourceId
import com.wdtt.plus.account.WdttOfflinePreview
import com.wdtt.plus.account.encodeWdttImportUserOverrides
import com.wdtt.plus.account.parseWdttImportUserOverrides
import com.wdtt.plus.account.validateWdttImportUserOverrides
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext
import kotlinx.coroutines.launch
import java.util.UUID
import java.time.Instant
import java.util.Locale
import java.util.Calendar
import java.util.TimeZone
import java.math.BigDecimal

/**
 * Administrator WDTT migration flow. Passwords and one-time setup tokens remain
 * in Compose memory only; only non-secret recovery identifiers use saved instance state.
 */
@Composable
internal fun WdttImportWizard(
    onClose: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val api = remember { WdttImportApi() }
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    val activity = remember(context) { context.findActivity() }
    DisposableEffect(activity) {
        val window = activity?.window
        val hadSecureFlag = window?.attributes?.flags?.and(WindowManager.LayoutParams.FLAG_SECURE) != 0
        window?.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
        onDispose {
            if (window != null && !hadSecureFlag) {
                window.clearFlags(WindowManager.LayoutParams.FLAG_SECURE)
            }
        }
    }
    val systemClipboard = remember(context) {
        context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
    }
    var email by remember { mutableStateOf("") }
    var adminPassword by remember { mutableStateOf("") }
    var adminToken by remember { mutableStateOf<String?>(null) }
    var panelUrl by remember { mutableStateOf("") }
    var panelUsername by remember { mutableStateOf("") }
    var panelPassword by remember { mutableStateOf("") }
    var plans by remember { mutableStateOf<List<WdttImportPlan>>(emptyList()) }
    var selectedPlan by remember { mutableStateOf<WdttImportPlan?>(null) }
    var planMenu by remember { mutableStateOf(false) }
    var preview by remember { mutableStateOf<WdttImportPreview?>(null) }
    val selectedKeys = remember { mutableStateListOf<String>() }
    var userOverrides by remember { mutableStateOf<Map<String, WdttImportUserOverride>>(emptyMap()) }
    var editingUser by remember { mutableStateOf<WdttImportPreviewUser?>(null) }
    var editingOverride by remember { mutableStateOf<WdttImportUserOverride?>(null) }
    var committed by remember { mutableStateOf<List<WdttImportAccountResult>>(emptyList()) }
    var recoveryAccounts by remember { mutableStateOf<List<WdttImportAccountResult>>(emptyList()) }
    var recoveryPendingKeys by rememberSaveable { mutableStateOf<List<String>>(emptyList()) }
    var recoverySourceKeys by rememberSaveable { mutableStateOf<List<String>>(emptyList()) }
    var recoveryNotFoundCount by rememberSaveable { mutableStateOf(0) }
    var recoveryAlreadyActiveCount by rememberSaveable { mutableStateOf(0) }
    var recoveryCompletedWithTokens by rememberSaveable { mutableStateOf(false) }
    var committedSourceNamespace by rememberSaveable { mutableStateOf<String?>(null) }
    var recoveryPanelUrl by rememberSaveable { mutableStateOf("") }
    var recoveryPanelUsername by rememberSaveable { mutableStateOf("") }
    var recoveryPlanId by rememberSaveable { mutableStateOf("") }
    var recoveryOverridesJson by rememberSaveable { mutableStateOf("[]") }
    var recoveryPassword by remember { mutableStateOf("") }
    val visibleSetupTokens by rememberUpdatedState(committed.map { it.setupToken })
    var lastCopiedSetupToken by remember { mutableStateOf<String?>(null) }

    // Do not leave a one-time credential on the system clipboard after this wizard closes.
    DisposableEffect(systemClipboard) {
        onDispose {
            // Clear a one-time credential from the clipboard before dropping the
            // in-memory token references used to identify that clipboard value.
            val currentText = runCatching {
                systemClipboard.primaryClip
                    ?.takeIf { it.itemCount > 0 }
                    ?.getItemAt(0)
                    ?.coerceToText(context)
                    ?.toString()
            }.getOrNull()
            if (currentText != null && (currentText == lastCopiedSetupToken || currentText in visibleSetupTokens)) {
                runCatching { systemClipboard.setPrimaryClip(ClipData.newPlainText("", "")) }
            }
            adminPassword = ""
            adminToken = null
            panelPassword = ""
            recoveryPassword = ""
            committed = emptyList()
            recoveryAccounts = emptyList()
            lastCopiedSetupToken = null
        }
    }
    var idempotencyKey by rememberSaveable { mutableStateOf(UUID.randomUUID().toString()) }
    var commitOutcomeUnknown by rememberSaveable { mutableStateOf(false) }
    var loading by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var status by remember { mutableStateOf<String?>(null) }
    var offlineUri by remember { mutableStateOf<Uri?>(null) }
    var offlineBackupPassword by remember { mutableStateOf("") }
    var offlinePreview by remember { mutableStateOf<WdttOfflinePreview?>(null) }
    val selectedOfflineFingerprints = remember { mutableStateListOf<String>() }
    var offlineSourceNamespace by remember { mutableStateOf<String?>(null) }
    var offlineCommitIdempotencyKey by rememberSaveable { mutableStateOf(UUID.randomUUID().toString()) }
    var offlineCommitPlanId by rememberSaveable { mutableStateOf<String?>(null) }
    var offlineCommitUnknown by rememberSaveable { mutableStateOf(false) }
    var offlineReviewOpen by remember { mutableStateOf(false) }
    var offlineSearch by rememberSaveable { mutableStateOf("") }
    var offlineStatusFilter by rememberSaveable { mutableStateOf("all") }
    val filteredOfflineClients = remember(offlinePreview, offlineSearch, offlineStatusFilter) {
        offlinePreview?.let {
            filterWdttOfflinePreviewClients(it.clients, offlineSearch, offlineStatusFilter)
        }.orEmpty()
    }
    DisposableEffect(Unit) {
        onDispose { offlineBackupPassword = "" }
    }
    val offlineFilePicker = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.OpenDocument(),
        onResult = { uri ->
            val preserveUnknownOfflineCommit = commitOutcomeUnknown && recoverySourceKeys.isNotEmpty()
            offlineUri = uri
            offlinePreview = null
            offlineSourceNamespace = null
            if (!preserveUnknownOfflineCommit) {
                offlineCommitUnknown = false
                offlineCommitPlanId = null
                offlineCommitIdempotencyKey = UUID.randomUUID().toString()
            }
            selectedOfflineFingerprints.clear()
            offlineSearch = ""
            offlineStatusFilter = "all"
            offlineBackupPassword = ""
            status = if (uri == null) null else "Файл выбран. Пароль будет использован только локально."
        },
    )

    // Capture only state restored at composition start; a partial recovery must not
    // reset its unresolved queue during the same process.
    val restoredRecoveryNeedsTokens = remember {
        shouldRestoreWdttRecoveryAfterProcessDeath(
            recoveryCompletedWithTokens,
            committed.size,
            recoverySourceKeys,
        )
    }
    LaunchedEffect(restoredRecoveryNeedsTokens) {
        if (restoredRecoveryNeedsTokens) {
            commitOutcomeUnknown = true
            recoveryPendingKeys = recoverySourceKeys
            recoveryAccounts = emptyList()
            recoveryNotFoundCount = 0
            recoveryAlreadyActiveCount = 0
            status = "Одноразовые токены не сохранились после перезапуска. Если вы их не сохранили, повторно проверьте импорт и выпустите новые."
        }
    }

    fun runRequest(block: suspend () -> Unit) {
        if (loading) return
        loading = true
        error = null
        status = null
        scope.launch {
            try {
                block()
            } catch (failure: Exception) {
                if (failure is CancellationException) throw failure
                error = when (failure) {
                    is AccountApiException -> failure.message
                    else -> "Не удалось выполнить операцию. Проверьте соединение и повторите."
                }
            } finally {
                loading = false
            }
        }
    }

    fun clearRecoveryRequestMetadata() {
        recoveryPanelUrl = ""
        recoveryPanelUsername = ""
        recoveryPlanId = ""
        recoveryOverridesJson = "[]"
        recoveryPassword = ""
    }

    fun invalidatePreviewForSourceChange() {
        preview = null
        selectedKeys.clear()
        committedSourceNamespace = null
        idempotencyKey = UUID.randomUUID().toString()
        commitOutcomeUnknown = false
        recoverySourceKeys = emptyList()
        recoveryPendingKeys = emptyList()
        recoveryCompletedWithTokens = false
        clearRecoveryRequestMetadata()
        status = "Источник изменён. Повторно проверьте данные перед переносом."
    }

    fun recoverPendingTokens() {
        val token = adminToken ?: return
        val namespace = committedSourceNamespace ?: return
        val pending = (recoveryPendingKeys.ifEmpty { recoverySourceKeys }).toList()
        if (pending.isEmpty()) return
        runRequest {
            // Let the original commit transaction finish or roll back before checking its rows.
            delay(1_000L)
            val unresolved = mutableListOf<String>()
            val recoveredNow = mutableListOf<WdttImportAccountResult>()
            var notFoundNow = 0
            var activeNow = 0
            for (sourceKey in pending) {
                try {
                    recoveredNow += api.reissueSetupToken(
                        adminAccessToken = token,
                        sourceNamespace = namespace,
                        sourceFingerprint = sourceKey,
                    )
                } catch (failure: Exception) {
                    if (failure is CancellationException) throw failure
                    when ((failure as? AccountApiException)?.httpStatusCode) {
                        404 -> { unresolved += sourceKey; notFoundNow++ }
                        409 -> activeNow++
                        else -> unresolved += sourceKey
                    }
                }
            }
            val allRecovered = (recoveryAccounts + recoveredNow).distinctBy { it.sourceFingerprint }
            recoveryAccounts = allRecovered
            recoveryCompletedWithTokens = allRecovered.isNotEmpty()
            recoveryPendingKeys = unresolved
            recoveryNotFoundCount = notFoundNow
            recoveryAlreadyActiveCount += activeNow
            if (unresolved.isEmpty()) {
                committed = allRecovered
                recoveryCompletedWithTokens = allRecovered.isNotEmpty()
                if (allRecovered.isEmpty()) recoverySourceKeys = emptyList()
                userOverrides = emptyMap()
                clearRecoveryRequestMetadata()
                commitOutcomeUnknown = false
                offlineCommitUnknown = false
                offlineCommitPlanId = null
                panelPassword = ""
                panelUsername = ""
                panelUrl = ""
                selectedKeys.clear()
                preview = null
                status = "Восстановлено токенов: ${allRecovered.size}; временных ответов «не найдено»: $recoveryNotFoundCount; уже активировано: $recoveryAlreadyActiveCount."
            } else {
                status = "Восстановлено токенов: ${allRecovered.size}; временных ответов «не найдено»: $recoveryNotFoundCount; уже активировано: $recoveryAlreadyActiveCount; осталось проверить: ${unresolved.size}. Подождите и повторите проверку: сервер мог ещё завершать исходную транзакцию."
            }
        }
    }

    fun retryAmbiguousCommit() {
        val token = adminToken ?: return
        val password = recoveryPassword
        recoveryPassword = ""
        val panel = recoveryPanelUrl
        val username = recoveryPanelUsername
        val planId = recoveryPlanId
        val keys = recoverySourceKeys.toList()
        if (password.isEmpty() || panel.isBlank() || username.isBlank() || planId.isBlank() || keys.isEmpty()) return
        val overrides = try {
            parseWdttImportUserOverrides(recoveryOverridesJson)
        } catch (failure: Exception) {
            error = "Не удалось восстановить параметры повтора. Начните предпросмотр заново после проверки статуса импорта."
            return
        }
        runRequest {
            val result = try {
                api.commit(
                    adminAccessToken = token,
                    panelUrl = panel,
                    username = username,
                    password = password,
                    planId = planId,
                    idempotencyKey = idempotencyKey,
                    selectedSourceKeys = keys,
                    userOverrides = overrides,
                )
            } catch (failure: Exception) {
                val httpStatus = (failure as? AccountApiException)?.httpStatusCode
                val knownRejection = failure is IllegalArgumentException ||
                    (failure is AccountApiException && httpStatus != null &&
                        httpStatus in 400..499 && httpStatus != 409)
                if (knownRejection) {
                    commitOutcomeUnknown = false
                    recoverySourceKeys = emptyList()
                    recoveryPendingKeys = emptyList()
                    recoveryCompletedWithTokens = false
                    committedSourceNamespace = null
                    clearRecoveryRequestMetadata()
                } else {
                    commitOutcomeUnknown = true
                    status = if (httpStatus == 409) {
                        "Сервер уже зафиксировал этот импорт. Используйте проверку и перевыпуск одноразовых токенов."
                    } else {
                        "Повторный запрос не получил подтверждённый результат. Не меняйте ключ или выбор; проверьте импорт и повторите восстановление."
                    }
                }
                throw failure
            }
            committed = result.accounts
            recoveryAccounts = emptyList()
            recoveryPendingKeys = emptyList()
            recoveryCompletedWithTokens = result.accounts.isNotEmpty()
            commitOutcomeUnknown = false
            userOverrides = emptyMap()
            panelPassword = ""
            panelUsername = ""
            panelUrl = ""
            selectedKeys.clear()
            preview = null
            clearRecoveryRequestMetadata()
            status = "Повторный запрос с тем же ключом завершён. Импортировано: ${result.imported}."
        }
    }

    Column(
        modifier = modifier.fillMaxSize().padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text("Перенос WDTT", style = MaterialTheme.typography.headlineSmall, modifier = Modifier.weight(1f))
            TextButton(
                enabled = !loading && !commitOutcomeUnknown && !(recoveryCompletedWithTokens && committed.isNotEmpty()),
                onClick = {
                    val token = adminToken
                    if (token == null) onClose()
                    else runRequest {
                        api.logoutAdmin(token)
                        adminToken = null
                        onClose()
                    }
                },
            ) { Text("Закрыть") }
        }
        error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        status?.let { Text(it, color = MaterialTheme.colorScheme.primary) }
        if (loading) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                CircularProgressIndicator()
                Text("Выполняется…")
            }
        }

        Card(Modifier.fillMaxWidth()) {
            Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text("Локальный импорт резервной копии TARVIS", style = MaterialTheme.typography.titleMedium)
                Text(
                    "Файл открывается на устройстве. Пароль не отправляется на сервер. Сейчас доступен безопасный предпросмотр; создание аккаунтов из этого локального файла ещё не подключено.",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Button(
                    enabled = !loading && (!commitOutcomeUnknown || offlinePreview == null || committedSourceNamespace != offlineSourceNamespace),
                    onClick = { offlineFilePicker.launch(arrayOf("*/*")) },
                ) { Text(if (offlineUri == null) "Выбрать файл .wdtt или .json" else "Выбрать другой файл") }
                if (offlineUri != null) {
                    OutlinedTextField(
                        value = offlineBackupPassword,
                        onValueChange = { offlineBackupPassword = it },
                        label = { Text("Пароль .wdtt (для JSON не нужен)") },
                        modifier = Modifier.fillMaxWidth(),
                        singleLine = true,
                        visualTransformation = PasswordVisualTransformation(),
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                        enabled = !loading,
                    )
                    Button(
                        enabled = !loading,
                        onClick = {
                            val selectedUri = offlineUri ?: return@Button
                            runRequest {
                                // Allocate the mutable secret only after runRequest accepts
                                // the operation; a duplicate tap must not strand an unwiped copy.
                                val passwordChars = offlineBackupPassword.toCharArray()
                                offlineBackupPassword = ""
                                var document: ByteArray? = null
                                var database: ByteArray? = null
                                var sourceHost: String? = null
                                var displayName = ""
                                try {
                                    document = withContext(kotlinx.coroutines.Dispatchers.IO) {
                                        displayName = context.contentResolver.query(
                                            selectedUri,
                                            arrayOf(OpenableColumns.DISPLAY_NAME),
                                            null,
                                            null,
                                            null,
                                        )?.use { cursor ->
                                            val column = cursor.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                                            if (column >= 0 && cursor.moveToFirst()) cursor.getString(column) else null
                                        }.orEmpty()
                                        require(
                                            displayName.isBlank() ||
                                                displayName.endsWith(".wdtt", ignoreCase = true) ||
                                                displayName.endsWith(".json", ignoreCase = true)
                                        ) { "Выберите файл .wdtt или JSON-экспорт." }
                                        val descriptor = context.contentResolver.openAssetFileDescriptor(selectedUri, "r")
                                            ?: throw IllegalArgumentException("Не удалось открыть файл.")
                                        descriptor.use { asset ->
                                            asset.createInputStream().use { stream ->
                                                readBoundedWdttOfflineDocument(stream, asset.length)
                                            }
                                        }
                                    }
                                    database = withContext(kotlinx.coroutines.Dispatchers.Default) {
                                        val decoded = WdttOfflineBackupDecryptor.decodeSelectedDocumentWithMetadata(
                                            document!!,
                                            displayName,
                                            passwordChars,
                                        )
                                        sourceHost = decoded.sourceHost
                                        decoded.database
                                    }
                                    val sourceId = stableWdttOfflineSourceId(document!!, sourceHost)
                                    val authenticatedToken = adminToken
                                    val identityKey = if (authenticatedToken != null) {
                                        // Authenticated previews use the server's namespace key so
                                        // fingerprints are compatible with the offline commit API.
                                        api.offlineIdentityKey(authenticatedToken, sourceId)
                                    } else {
                                        WdttIdentityKey.getOrCreate()
                                    }
                                    try {
                                        offlinePreview = WdttOfflineBackupPreviewBuilder.build(
                                            database!!,
                                            sourceId,
                                            identityKey,
                                        )
                                    } finally {
                                        (identityKey as? com.wdtt.plus.account.WdttOfflineIdentityKey)?.destroy()
                                    }
                                    selectedOfflineFingerprints.clear()
                                    offlineSourceNamespace = sourceId
                                    val resumeOfflineCommit = commitOutcomeUnknown &&
                                        committedSourceNamespace == sourceId &&
                                        recoverySourceKeys.isNotEmpty()
                                    if (resumeOfflineCommit) {
                                        selectedOfflineFingerprints.addAll(recoverySourceKeys)
                                        offlineCommitUnknown = true
                                    } else if (!commitOutcomeUnknown) {
                                        offlineCommitIdempotencyKey = UUID.randomUUID().toString()
                                        offlineCommitPlanId = null
                                        offlineCommitUnknown = false
                                    }
                                    offlineSearch = ""
                                    offlineStatusFilter = "all"
                                    status = if (resumeOfflineCommit) {
                                        "Предпросмотр восстановлен. Выбранные записи и ключ повтора сохранены."
                                    } else {
                                        "Локальный предпросмотр готов. Исходные пароли и VPN-ключи не включены."
                                    }
                                } finally {
                                    passwordChars.fill('\u0000')
                                    document?.fill(0)
                                    database?.fill(0)
                                }
                            }
                        },
                    ) { Text("Расшифровать и проверить локально") }
                }
                offlinePreview?.let { local ->
                    Text(
                        "Пользователей: ${local.totalClients} · активных: ${local.activeClients} · истекших: ${local.expiredClients} · отключённых: ${local.disabledClients} · требуют проверки: ${local.reviewClients} · устройств: ${local.boundDevices}",
                        style = MaterialTheme.typography.bodySmall,
                    )
                    OutlinedTextField(
                        value = offlineSearch,
                        onValueChange = { offlineSearch = it.take(80) },
                        label = { Text("Поиск по имени или устройству") },
                        modifier = Modifier.fillMaxWidth(),
                        singleLine = true,
                    )
                    Row(
                        modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        TextButton(onClick = { offlineStatusFilter = "all" }) {
                            Text(if (offlineStatusFilter == "all") "• Все" else "Все")
                        }
                        TextButton(onClick = { offlineStatusFilter = "active" }) {
                            Text(if (offlineStatusFilter == "active") "• Активные" else "Активные")
                        }
                        TextButton(onClick = { offlineStatusFilter = "expired" }) {
                            Text(if (offlineStatusFilter == "expired") "• Истекшие" else "Истекшие")
                        }
                        TextButton(onClick = { offlineStatusFilter = "disabled" }) {
                            Text(if (offlineStatusFilter == "disabled") "• Отключённые" else "Отключённые")
                        }
                        TextButton(onClick = { offlineStatusFilter = "unknown" }) {
                            Text(if (offlineStatusFilter == "unknown") "• Проверка" else "Проверка")
                        }
                    }
                    Text(
                        "Показано: ${filteredOfflineClients.size} из ${local.totalClients} · выбрано: ${selectedOfflineFingerprints.size}",
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        TextButton(
                            onClick = {
                                filteredOfflineClients
                                    .filter(::isWdttOfflinePreviewClientSelectable)
                                    .map { it.sourceFingerprint }
                                    .filterNot { selectedOfflineFingerprints.contains(it) }
                                    .take((20 - selectedOfflineFingerprints.size).coerceAtLeast(0))
                                    .forEach { selectedOfflineFingerprints.add(it) }
                            },
                            enabled = !offlineCommitUnknown && filteredOfflineClients.any(::isWdttOfflinePreviewClientSelectable),
                        ) { Text("Выбрать видимые") }
                        TextButton(
                            onClick = {
                                val visible = filteredOfflineClients.map { it.sourceFingerprint }.toSet()
                                selectedOfflineFingerprints.removeAll { it in visible }
                            },
                            enabled = !offlineCommitUnknown && filteredOfflineClients.any { selectedOfflineFingerprints.contains(it.sourceFingerprint) },
                        ) { Text("Снять выбор") }
                    }
                    if (filteredOfflineClients.isEmpty()) {
                        Text(
                            "По заданным условиям записей нет.",
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    LazyColumn(
                        modifier = Modifier.heightIn(max = 260.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        itemsIndexed(filteredOfflineClients) { _, user ->
                            Card(Modifier.fillMaxWidth()) {
                                Column(Modifier.padding(10.dp)) {
                                    Row(verticalAlignment = Alignment.CenterVertically) {
                                        Checkbox(
                                            checked = selectedOfflineFingerprints.contains(user.sourceFingerprint),
                                            enabled = !offlineCommitUnknown && isWdttOfflinePreviewClientSelectable(user),
                                            onCheckedChange = { checked ->
                                                if (checked) {
                                                    if (!selectedOfflineFingerprints.contains(user.sourceFingerprint) &&
                                                        selectedOfflineFingerprints.size < 20
                                                    ) {
                                                        selectedOfflineFingerprints.add(user.sourceFingerprint)
                                                    }
                                                } else {
                                                    selectedOfflineFingerprints.remove(user.sourceFingerprint)
                                                }
                                            },
                                        )
                                        Text(
                                            user.label.ifBlank { "Запись без имени" },
                                            style = MaterialTheme.typography.titleSmall,
                                        )
                                    }
                                    val statusLabel = when (user.accessStatus) {
                                        "active" -> "активен"
                                        "expired" -> "истёк"
                                        "disabled" -> "отключён"
                                        else -> "неизвестен"
                                    }
                                    Text("Статус: $statusLabel")
                                    if (!user.importable) {
                                        val reasons = buildList {
                                            if (user.accessStatus != "active") add("статус не подтверждён как активный")
                                            if (!user.activeKnown) add("нет подтверждённого статуса")
                                            if (user.expiryNeedsReview) add("не указан срок действия")
                                            if (user.sourceDeviceLimit !in 1..20) add("лимит устройств вне диапазона 1–20")
                                            if (user.boundDevices > user.sourceDeviceLimit || user.boundDevices > 20 || user.deviceIds.size > 20) add("требуется проверка привязанных устройств")
                                            if (user.quotaMode == "split") add("раздельная квота не поддерживается")
                                            if (!user.quotaMetadataConsistent) add("значения квоты противоречат друг другу")
                                            if (!user.speedMetadataConsistent) add("значения ограничения скорости противоречат друг другу")
                                            if (!user.trafficMetadataConsistent) add("счётчики использованного трафика противоречат друг другу")
                                            if (user.quotaMode.isEmpty() && user.quotaBytes > 0L && user.quotaBytesForImport == 0L) add("неясный тип квоты")
                                            if (user.quotaHeld) add("исходная квота удерживается")
                                        }
                                        Text(
                                            "Перенос заблокирован: " + reasons.joinToString("; "),
                                            color = MaterialTheme.colorScheme.error,
                                            style = MaterialTheme.typography.bodySmall,
                                        )
                                    }
                                    val expiryLabel = when {
                                        user.neverExpires -> "без ограничения срока"
                                        user.expiresAtEpochSeconds != null -> Instant.ofEpochSecond(user.expiresAtEpochSeconds).toString()
                                        else -> "не указан"
                                    }
                                    Text("Окончание: $expiryLabel")
                                    if (user.hasBoundDevice) {
                                        if (user.deviceFound) {
                                            val deviceLabel = listOf(user.deviceName, user.deviceModel)
                                                .filter { it.isNotBlank() }
                                                .joinToString(" · ")
                                                .ifBlank { "запись устройства найдена" }
                                            Text("Устройство: $deviceLabel")
                                        } else {
                                            Text(
                                                "Есть привязка, но запись устройства отсутствует в резервной копии.",
                                                color = MaterialTheme.colorScheme.error,
                                            )
                                        }
                                    } else {
                                        Text("Привязанных устройств: нет")
                                    }
                                    if (user.quotaMode == "split") {
                                        val downloadQuota = if (user.downloadQuotaBytes == 0L) "без ограничения" else "${user.downloadQuotaBytes} байт"
                                        val uploadQuota = if (user.uploadQuotaBytes == 0L) "без ограничения" else "${user.uploadQuotaBytes} байт"
                                        Text(
                                            "Квота ↓ $downloadQuota / ↑ $uploadQuota; " +
                                                "использовано ↓ ${user.downloadUsedBytes} / ↑ ${user.uploadUsedBytes} байт",
                                        )
                                    } else {
                                        val quotaLabel = if (user.quotaBytes == 0L) "без ограничения" else "${user.quotaBytes} байт"
                                        Text("Квота: $quotaLabel · использовано: ${user.usedBytes} байт")
                                    }
                                    Text("Трафик: ↓ ${user.downBytes} байт / ↑ ${user.upBytes} байт")
                                    val downSpeed = if (user.downloadKbps == 0L) "без ограничения" else "${user.downloadKbps} Кбит/с"
                                    val upSpeed = if (user.uploadKbps == 0L) "без ограничения" else "${user.uploadKbps} Кбит/с"
                                    Text("Скорость: ↓ $downSpeed / ↑ $upSpeed")
                                    if (user.trafficDays > 0) Text("Дней истории трафика: ${user.trafficDays}")
                                    if (user.quotaHeld) {
                                        Text("В исходной базе установлен признак удержания квоты.", color = MaterialTheme.colorScheme.error)
                                    }
                                }
                            }
                        }
                    }
                    val offlineChosen = local.clients.filter {
                        it.sourceFingerprint in selectedOfflineFingerprints
                    }
                    val offlinePlan = selectedPlan
                    val offlineRetryMatches = offlineCommitUnknown &&
                        committedSourceNamespace == offlineSourceNamespace &&
                        recoverySourceKeys.isNotEmpty() &&
                        recoverySourceKeys.toSet() == selectedOfflineFingerprints.toSet() &&
                        offlineCommitPlanId == offlinePlan?.id
                    val offlineCanCommit = !commitOutcomeUnknown &&
                        adminToken != null &&
                        offlineSourceNamespace != null &&
                        offlinePlan != null &&
                        offlineChosen.isNotEmpty() &&
                        offlineChosen.size <= 20 &&
                        offlineChosen.all { user ->
                            isWdttOfflinePreviewClientSelectable(user) &&
                                user.sourceDeviceLimit in 1..offlinePlan.maxDevices &&
                                user.boundDevices <= user.sourceDeviceLimit
                        }
                    if (adminToken == null) {
                        Text(
                            "Для переноса войдите как администратор, затем повторно расшифруйте файл: предпросмотр до входа не используется для импорта.",
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    } else {
                        Text(
                            "Тариф: " + (offlinePlan?.name ?: "не выбран") + ". Учитываются только подтверждённые активные записи; устройства потребуется зарегистрировать заново.",
                            style = MaterialTheme.typography.bodySmall,
                        )
                        Button(
                            enabled = !loading && (offlineCanCommit || offlineRetryMatches),
                            onClick = { offlineReviewOpen = true },
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Text(if (offlineCommitUnknown) "Повторить безопасно тот же запрос" else "Проверить перенос (" + selectedOfflineFingerprints.size + ")")
                        }
                    }
                    if (offlineReviewOpen) {
                        AlertDialog(
                            onDismissRequest = { if (!loading) offlineReviewOpen = false },
                            title = { Text("Подтверждение офлайн-переноса") },
                            text = {
                                Column(
                                    modifier = Modifier.heightIn(max = 320.dp).verticalScroll(rememberScrollState()),
                                    verticalArrangement = Arrangement.spacedBy(8.dp),
                                ) {
                                    Text("Будет создано аккаунтов: " + offlineChosen.size + ".")
                                    Text("Тариф: " + (offlinePlan?.name ?: "не выбран") + ".")
                                    offlineChosen.forEach { user ->
                                        val quotaLabel = if (user.quotaBytesForImport == 0L) "без ограничения" else user.quotaBytesForImport.toString() + " байт"
                                        val expiryLabel = user.expiresAtEpochSeconds?.let { Instant.ofEpochSecond(it).toString() } ?: "без ограничения срока"
                                        val monthlyExtra = maxOf(user.boundDevices - 5, 0) * 20L
                                        val trafficLabel = when {
                                            !user.trafficUsedKnown -> "неизвестен"
                                            user.trafficUsedLabel.isNotBlank() -> user.trafficUsedLabel
                                            else -> user.trafficUsedBytes.toString() + " байт"
                                        }
                                        val downSpeedLabel = if (user.maxDownMbps == 0.0) {
                                            "без ограничения"
                                        } else {
                                            user.maxDownMbps.toString() + " Мбит/с"
                                        }
                                        val upSpeedLabel = if (user.maxUpMbps == 0.0) {
                                            "без ограничения"
                                        } else {
                                            user.maxUpMbps.toString() + " Мбит/с"
                                        }
                                        Text(
                                            (user.label.ifBlank { "Запись без имени" }) +
                                                " · устройства " + user.boundDevices + "/" + user.sourceDeviceLimit +
                                                " · квота " + quotaLabel +
                                                " · использовано " + trafficLabel +
                                                " · скорость ↓ " + downSpeedLabel + " / ↑ " + upSpeedLabel +
                                                " · окончание " + expiryLabel +
                                                " · доп. устройства " + monthlyExtra + " ₽/мес.",
                                            style = MaterialTheme.typography.bodySmall,
                                        )
                                    }
                                    Text("Старые пароли, VPN-ключи и сетевые адреса не переносятся. Для новых аккаунтов будут созданы одноразовые токены установки пароля.")
                                    Text("Устройства и VPN-конфигурации нужно зарегистрировать заново.")
                                    if (offlineCommitUnknown) {
                                        Text("Предыдущий ответ сервера не получен. Повтор будет отправлен с тем же ключом идемпотентности.")
                                    }
                                }
                            },
                            confirmButton = {
                                TextButton(
                                    enabled = !loading && (offlineCanCommit || offlineRetryMatches),
                                    onClick = {
                                        val token = adminToken ?: return@TextButton
                                        val namespace = offlineSourceNamespace ?: return@TextButton
                                        val plan = offlinePlan ?: return@TextButton
                                        val chosen = offlineChosen.toList()
                                        offlineReviewOpen = false
                                        runRequest {
                                            val identityKey = api.offlineIdentityKey(token, namespace)
                                            try {
                                                val records = chosen.map { user ->
                                                    val billable = maxOf(user.boundDevices - 5, 0)
                                                    WdttOfflineImportRecord(
                                                        sourceKey = user.sourceFingerprint,
                                                        username = "wdtt_" + user.sourceFingerprint.take(20),
                                                        displayName = user.label,
                                                        active = true,
                                                        activeKnown = user.activeKnown,
                                                        expiryNeedsReview = user.expiryNeedsReview,
                                                        boundDevices = user.boundDevices,
                                                        billableDevices = billable,
                                                        extraDeviceMonthlyKopecks = billable * 2_000L,
                                                        sourceDeviceLimit = user.sourceDeviceLimit,
                                                        targetDeviceLimit = user.sourceDeviceLimit,
                                                        quotaBytes = user.quotaBytesForImport,
                                                        trafficUsedBytes = user.trafficUsedBytes,
                                                        trafficUsedKnown = user.trafficUsedKnown,
                                                        trafficUsedLabel = user.trafficUsedLabel,
                                                        maxDownMbps = user.maxDownMbps,
                                                        maxUpMbps = user.maxUpMbps,
                                                        requiresPasswordReset = true,
                                                        duplicate = false,
                                                        importable = user.importable,
                                                        expiresAt = user.expiresAtEpochSeconds?.let(Instant::ofEpochSecond),
                                                        deviceIds = user.deviceIds,
                                                    )
                                                }
                                                committedSourceNamespace = namespace
                                                if (!offlineCommitUnknown) offlineCommitPlanId = plan.id
                                                recoverySourceKeys = chosen.map { it.sourceFingerprint }
                                                recoveryPendingKeys = recoverySourceKeys
                                                commitOutcomeUnknown = true
                                                offlineCommitUnknown = true
                                                val result = api.offlineCommit(
                                                    adminAccessToken = token,
                                                    sourceNamespace = namespace,
                                                    planId = plan.id,
                                                    idempotencyKey = offlineCommitIdempotencyKey,
                                                    identityKey = identityKey,
                                                    records = records,
                                                )
                                                committed = result.accounts
                                                committedSourceNamespace = namespace
                                                recoveryAccounts = emptyList()
                                                recoveryCompletedWithTokens = false
                                                recoveryNotFoundCount = 0
                                                recoveryAlreadyActiveCount = 0
                                                offlineCommitUnknown = false
                                                offlineCommitPlanId = null
                                                commitOutcomeUnknown = false
                                                offlinePreview = null
                                                selectedOfflineFingerprints.clear()
                                                status = "Импортировано аккаунтов: " + result.imported + ". Сохраните одноразовые токены для соответствующих пользователей."
                                            } catch (failure: Exception) {
                                                val code = (failure as? AccountApiException)?.httpStatusCode
                                                if (code != null && code in 400..499 && code != 408 && code != 409 && code != 429) {
                                                    offlineCommitUnknown = false
                                                    recoverySourceKeys = emptyList()
                                                    recoveryPendingKeys = emptyList()
                                                    committedSourceNamespace = null
                                                    offlineCommitPlanId = null
                                                } else {
                                                    offlineCommitUnknown = true
                                                }
                                                commitOutcomeUnknown = offlineCommitUnknown
                                                throw failure
                                            } finally {
                                                (identityKey as? com.wdtt.plus.account.WdttOfflineIdentityKey)?.destroy()
                                            }
                                        }
                                    },
                                ) { Text("Подтвердить и перенести") }
                            },
                            dismissButton = {
                                TextButton(onClick = { offlineReviewOpen = false }, enabled = !loading) {
                                    Text("Отмена")
                                }
                            },
                        )
                    }
                }
            }
        }

        if (commitOutcomeUnknown && recoveryPendingKeys.isNotEmpty() && adminToken != null) {
            Button(
                enabled = !loading,
                onClick = { recoverPendingTokens() },
                modifier = Modifier.fillMaxWidth(),
            ) {
                Text("Проверить результат импорта и восстановить токены (" + recoveryPendingKeys.size + ")")
            }
        }

        if (adminToken == null) {
            Text("Вход администратора", style = MaterialTheme.typography.titleMedium)
            OutlinedTextField(
                value = email,
                onValueChange = { email = it },
                label = { Text("Email администратора") },
                modifier = Modifier.fillMaxWidth(),
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Email),
                singleLine = true,
            )
            OutlinedTextField(
                value = adminPassword,
                onValueChange = { adminPassword = it },
                label = { Text("Пароль администратора") },
                modifier = Modifier.fillMaxWidth(),
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                singleLine = true,
                visualTransformation = PasswordVisualTransformation(),
                enabled = !loading,
            )
            Button(
                enabled = !loading && email.isNotBlank() && adminPassword.isNotEmpty(),
                onClick = {
                    val pass = adminPassword
                    runRequest {
                        val token = api.loginAdmin(email, pass)
                        adminPassword = ""
                        val eligiblePlans = try {
                            api.plans(token)
                        } catch (failure: Exception) {
                            if (failure is CancellationException) {
                                runCatching { api.logoutAdmin(token) }
                                throw failure
                            }
                            runCatching { api.logoutAdmin(token) }
                            throw failure
                        }
                        plans = eligiblePlans
                        selectedPlan = if (commitOutcomeUnknown && offlineCommitPlanId != null) {
                            eligiblePlans.firstOrNull { it.id == offlineCommitPlanId } ?: eligiblePlans.firstOrNull()
                        } else {
                            eligiblePlans.firstOrNull()
                        }
                        adminToken = token
                        // A pre-login preview uses a device-local key. Discard it so the
                        // next decryption obtains the authenticated server-issued key.
                        val hadLocalPreview = offlinePreview != null
                        offlinePreview = null
                        selectedOfflineFingerprints.clear()
                        if (hadLocalPreview) {
                            status = "Вход выполнен. Повторно расшифруйте резервную копию для защищённого предпросмотра."
                        } else {
                            status = "Вход выполнен. Выберите источник WDTT."
                        }
                    }
                },
            ) { Text("Войти") }
        } else if (committed.isEmpty()) {
            Text("Подключение к панели WDTT", style = MaterialTheme.typography.titleMedium)
            OutlinedTextField(panelUrl, {
                if (panelUrl != it) {
                    panelUrl = it
                    invalidatePreviewForSourceChange()
                }
            }, label = { Text("HTTPS-адрес панели") },
                modifier = Modifier.fillMaxWidth(), singleLine = true, enabled = !loading && !commitOutcomeUnknown)
            OutlinedTextField(panelUsername, {
                if (panelUsername != it) {
                    panelUsername = it
                    invalidatePreviewForSourceChange()
                }
            }, label = { Text("Логин WDTT") },
                modifier = Modifier.fillMaxWidth(), singleLine = true, enabled = !loading && !commitOutcomeUnknown)
            OutlinedTextField(panelPassword, {
                if (panelPassword != it) {
                    panelPassword = it
                    invalidatePreviewForSourceChange()
                }
            }, label = { Text("Пароль WDTT") },
                modifier = Modifier.fillMaxWidth(),
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                singleLine = true,
                visualTransformation = PasswordVisualTransformation(),
                enabled = !loading && !commitOutcomeUnknown)
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("Тариф: ", style = MaterialTheme.typography.bodyMedium)
                TextButton(onClick = { planMenu = true }, enabled = plans.isNotEmpty() && !commitOutcomeUnknown) {
                    Text(selectedPlan?.name ?: "Нет доступных тарифов")
                }
                DropdownMenu(expanded = planMenu, onDismissRequest = { planMenu = false }) {
                    plans.forEach { plan ->
                        DropdownMenuItem(
                            text = { Text("${plan.name} · до ${plan.maxDevices} устройств") },
                            onClick = {
                                if (selectedPlan?.id != plan.id) {
                                    selectedPlan = plan
                                    idempotencyKey = UUID.randomUUID().toString()
                                    commitOutcomeUnknown = false
                                }
                                planMenu = false
                            },
                        )
                    }
                }
            }
            Button(
                enabled = !loading && !commitOutcomeUnknown && panelUrl.startsWith("https://", true) &&
                    panelUsername.isNotBlank() && panelPassword.isNotEmpty() && selectedPlan != null,
                onClick = {
                    val token = adminToken ?: return@Button
                    runRequest {
                        val result = api.preview(token, panelUrl, panelUsername, panelPassword)
                        preview = result
                        committedSourceNamespace = result.sourceNamespace
                        commitOutcomeUnknown = false
                        selectedKeys.clear()
                        userOverrides = emptyMap()
                        idempotencyKey = UUID.randomUUID().toString()
                        status = "Предпросмотр обновлён. Импортируемых записей: ${result.importable}."
                    }
                },
            ) { Text("Проверить и показать пользователей") }

            preview?.let { data ->
                Text("Источник ${data.sourceVersion}: всего ${data.total}, доступны ${data.importable}, дубликаты ${data.duplicates}, ошибки ${data.invalid}, системные записи пропущены ${data.skippedMain}.")
                Text("Выбрано: ${selectedKeys.size} из 20. Тариф должен поддерживать лимит устройств каждой записи.")
                if (!data.supportsUserOverrides) {
                    Text(
                        "Сервер пока не объявил поддержку индивидуальных параметров. Доступен общий тариф и исходные значения.",
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
                LazyColumn(
                    modifier = Modifier.weight(1f, fill = true),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    itemsIndexed(data.users, key = { index, user -> "${user.sourceKey}-$index" }) { _, user ->
                        val override = userOverrides[user.sourceKey]
                        val effectivePlanId = override?.planId?.takeIf { it.isNotBlank() } ?: selectedPlan?.id
                        val effectivePlan = plans.firstOrNull { it.id == effectivePlanId }
                        val effectiveDeviceLimit = override?.targetDeviceLimit ?: user.targetDeviceLimit
                        WdttPreviewUserRow(
                            user = user,
                            override = override,
                            effectivePlanName = effectivePlan?.name ?: "Общий тариф не выбран",
                            canEdit = data.supportsUserOverrides,
                            selected = user.sourceKey in selectedKeys,
                            enabled = user.importable && user.sourceKey.isNotBlank() &&
                                (selectedKeys.size < 20 || user.sourceKey in selectedKeys) &&
                                (effectivePlan?.maxDevices ?: 0) >= effectiveDeviceLimit && effectiveDeviceLimit >= user.boundDevices,
                            locked = commitOutcomeUnknown,
                            onEdit = {
                                editingUser = user
                                editingOverride = override ?: WdttImportUserOverride(
                                    sourceFingerprint = user.sourceKey,
                                    username = user.username,
                                    planId = "",
                                    expiresAt = user.expiresAt.orEmpty(),
                                    targetDeviceLimit = user.targetDeviceLimit,
                                    quotaBytes = user.quotaBytes,
                                )
                            },
                            onToggle = { checked ->
                                if (checked && user.sourceKey !in selectedKeys && selectedKeys.size < 20) {
                                    selectedKeys.add(user.sourceKey)
                                    idempotencyKey = UUID.randomUUID().toString()
                                    commitOutcomeUnknown = false
                                } else if (!checked && selectedKeys.remove(user.sourceKey)) {
                                    idempotencyKey = UUID.randomUUID().toString()
                                    commitOutcomeUnknown = false
                                }
                            },
                        )
                    }
                }
                if (commitOutcomeUnknown) {
                    Card(Modifier.fillMaxWidth()) {
                        Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            Text(
                                if (loading) "Перенос выполняется" else "Восстановление результата",
                                style = MaterialTheme.typography.titleSmall,
                                fontWeight = androidx.compose.ui.text.font.FontWeight.SemiBold,
                            )
                            Text(
                                if (loading) {
                                    "Запрос на перенос отправлен. Дождитесь ответа сервера; окно нельзя закрывать до подтверждения результата."
                                } else {
                                    "Сервер проверит каждую выбранную запись. Для импортированных, но ещё не активированных аккаунтов будет выпущен новый одноразовый токен; уже активированные записи останутся без нового токена, а ещё не найденные записи останутся в очереди повторной проверки."
                                },
                                style = MaterialTheme.typography.bodySmall,
                            )
                            if (!loading && adminToken != null && recoveryPanelUrl.isNotBlank()) {
                                Text(
                                    "Если импорт не был зафиксирован, можно вручную повторить тот же запрос с тем же ключом. Пароль WDTT не сохраняется.",
                                    style = MaterialTheme.typography.bodySmall,
                                )
                                OutlinedTextField(
                                    value = recoveryPassword,
                                    onValueChange = { recoveryPassword = it },
                                    label = { Text("Пароль панели WDTT для повтора") },
                                    modifier = Modifier.fillMaxWidth(),
                                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                                    singleLine = true,
                                    visualTransformation = PasswordVisualTransformation(),
                                    enabled = !loading,
                                )
                                Button(
                                    enabled = !loading && recoveryPassword.isNotEmpty() && recoveryPanelUsername.isNotBlank() &&
                                        recoveryPlanId.isNotBlank() && recoverySourceKeys.isNotEmpty(),
                                    onClick = { retryAmbiguousCommit() },
                                ) { Text("Повторить тот же импорт (тот же ключ)") }
                            }
                            Button(
                                enabled = !loading && adminToken != null &&
                                    !committedSourceNamespace.isNullOrBlank() && recoveryPendingKeys.isNotEmpty(),
                                onClick = { recoverPendingTokens() }
                            ) {
                                Text("Проверить импорт и восстановить токены (${recoveryPendingKeys.size})")
                            }
                            if (canConfirmWdttRecovery(recoveryCompletedWithTokens, recoveryPendingKeys)) {
                                TextButton(
                                    enabled = !loading,
                                    onClick = {
                                        recoverySourceKeys = emptyList()
                                        recoveryPendingKeys = emptyList()
                                        recoveryCompletedWithTokens = false
                                        recoveryAccounts = emptyList()
                                        recoveryNotFoundCount = 0
                                        recoveryAlreadyActiveCount = 0
                                        committedSourceNamespace = null
                                        commitOutcomeUnknown = false
                                        status = "Восстановление завершено. Продолжайте только если токены уже сохранены безопасным способом."
                                    },
                                ) {
                                    Text("Токены уже сохранены — завершить")
                                }
                            }
                        }
                    }
                }
                Button(
                    enabled = !loading && !commitOutcomeUnknown && selectedKeys.isNotEmpty() && selectedPlan != null &&
                        selectedKeys.size <= 20 && data.users.filter { it.sourceKey in selectedKeys }.all { user ->
                            val override = userOverrides[user.sourceKey]
                            val effectiveLimit = override?.targetDeviceLimit ?: user.targetDeviceLimit
                            val effectivePlanId = override?.planId?.takeIf { it.isNotBlank() } ?: selectedPlan?.id
                            val effectiveMax = plans.firstOrNull { it.id == effectivePlanId }?.maxDevices ?: 0
                            user.importable && effectiveLimit in 1..effectiveMax && effectiveLimit >= user.boundDevices
                        },
                    onClick = {
                        val token = adminToken ?: return@Button
                        val chosen = selectedKeys.toList()
                        val selectedOverrides = if (userOverrides.isEmpty()) {
                            emptyList()
                        } else {
                            chosen.map { sourceKey ->
                                userOverrides[sourceKey] ?: run {
                                    val sourceUser = data.users.firstOrNull { it.sourceKey == sourceKey }
                                        ?: return@Button
                                    WdttImportUserOverride(
                                        sourceFingerprint = sourceKey,
                                        username = sourceUser.username,
                                        planId = "",
                                        expiresAt = sourceUser.expiresAt.orEmpty(),
                                        targetDeviceLimit = sourceUser.targetDeviceLimit,
                                        quotaBytes = sourceUser.quotaBytes,
                                    )
                                }
                            }
                        }
                        recoveryPanelUrl = panelUrl
                        recoveryPanelUsername = panelUsername
                        recoveryPlanId = selectedPlan!!.id
                        recoveryOverridesJson = encodeWdttImportUserOverrides(selectedOverrides)
                        recoveryPassword = ""
                        commitOutcomeUnknown = true
                        recoverySourceKeys = chosen
                        committedSourceNamespace = preview?.sourceNamespace
                        recoveryPendingKeys = chosen
                        recoveryCompletedWithTokens = false
                        recoveryAccounts = emptyList()
                        recoveryNotFoundCount = 0
                        recoveryAlreadyActiveCount = 0
                        runRequest {
                            val result = try {
                                api.commit(
                                    adminAccessToken = token,
                                    panelUrl = panelUrl,
                                    username = panelUsername,
                                    password = panelPassword,
                                    planId = selectedPlan!!.id,
                                    idempotencyKey = idempotencyKey,
                                    selectedSourceKeys = chosen,
                                    userOverrides = selectedOverrides,
                                )
                            } catch (failure: Exception) {
                                val httpStatus = (failure as? AccountApiException)?.httpStatusCode
                                val knownRejection = failure is IllegalArgumentException ||
                                    (failure is AccountApiException && httpStatus != null &&
                                        httpStatus in 400..499 && httpStatus != 409)
                                panelPassword = ""
                                if (knownRejection) {
                                    commitOutcomeUnknown = false
                                    recoverySourceKeys = emptyList()
                                    recoveryPendingKeys = emptyList()
                                    recoveryCompletedWithTokens = false
                                    committedSourceNamespace = null
                                    recoverySourceKeys = emptyList()
                                    clearRecoveryRequestMetadata()
                                } else {
                                    commitOutcomeUnknown = true
                                    recoverySourceKeys = chosen
                                    committedSourceNamespace = preview?.sourceNamespace
                                    recoveryPendingKeys = chosen
                                    recoveryCompletedWithTokens = false
                                    recoveryAccounts = emptyList()
                                    recoveryNotFoundCount = 0
                                    recoveryAlreadyActiveCount = 0
                                    status = "Результат переноса не подтверждён. Не меняйте источник, тариф или выбор. Проверьте импорт через защищённый серверный перевыпуск токенов для выбранных записей."
                                }
                                throw failure
                            }
                            commitOutcomeUnknown = false
                            recoveryPendingKeys = emptyList()
                            recoverySourceKeys = chosen
                            recoveryCompletedWithTokens = result.accounts.isNotEmpty()
                            committedSourceNamespace = preview?.sourceNamespace
                            recoveryAccounts = emptyList()
                            committed = result.accounts
                            userOverrides = emptyMap()
                            clearRecoveryRequestMetadata()
                            panelPassword = ""
                            panelUsername = ""
                            panelUrl = ""
                            selectedKeys.clear()
                            preview = null
                            status = "Перенос завершён: ${result.imported}. Сохраните одноразовые ссылки и токены безопасным способом."
                        }
                    },
                ) { Text("Перенести выбранных (${selectedKeys.size})") }
            }
        } else {
            Text("Одноразовые данные активации", style = MaterialTheme.typography.titleMedium)
            Text("Токены отображаются только в этой сессии. Передайте каждому пользователю его собственный токен по защищённому каналу.")
            LazyColumn(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                items(count = committed.size, key = { index -> committed[index].sourceFingerprint }) { index ->
                    val account = committed[index]
                    Card(Modifier.fillMaxWidth()) {
                        Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                            Text(account.username, style = MaterialTheme.typography.titleMedium)
                            Text("Токен активации: ${account.setupToken}")
                            Text("Действителен до: ${account.setupTokenExpiresAt}")
                            Text("Устройства нужно зарегистрировать заново.")
                            TextButton(
                                enabled = !loading && committedSourceNamespace != null,
                                onClick = {
                                    val token = adminToken ?: return@TextButton
                                    val namespace = committedSourceNamespace ?: return@TextButton
                                    runRequest {
                                        val replacement = api.reissueSetupToken(
                                            adminAccessToken = token,
                                            sourceNamespace = namespace,
                                            sourceFingerprint = account.sourceFingerprint,
                                        )
                                        committed = committed.toMutableList().also { it[index] = replacement }
                                        status = "Одноразовый токен для ${replacement.username} перевыпущен. Предыдущий токен больше не используйте."
                                    }
                                },
                            ) { Text("Перевыпустить токен") }
                            TextButton(onClick = {
                                val setupToken = account.setupToken
                                val clip = ClipData.newPlainText("Одноразовый токен", setupToken)
                                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                                    clip.description.extras = PersistableBundle().apply {
                                        putBoolean(ClipDescription.EXTRA_IS_SENSITIVE, true)
                                    }
                                }
                                systemClipboard.setPrimaryClip(clip)
                                lastCopiedSetupToken = setupToken
                                scope.launch {
                                    delay(60_000L)
                                    val currentText = runCatching {
                                        systemClipboard.primaryClip
                                            ?.takeIf { it.itemCount > 0 }
                                            ?.getItemAt(0)
                                            ?.coerceToText(context)
                                            ?.toString()
                                    }.getOrNull()
                                    // Clear only if the clipboard still contains this token.
                                    if (currentText == setupToken) {
                                        runCatching {
                                            systemClipboard.setPrimaryClip(ClipData.newPlainText("", ""))
                                        }
                                        if (lastCopiedSetupToken == setupToken) lastCopiedSetupToken = null
                                    }
                                }
                            }) { Text("Скопировать токен") }
                        }
                    }
                }
            }
            if (recoveryCompletedWithTokens && committed.isNotEmpty()) {
                TextButton(
                    enabled = !loading,
                    onClick = {
                        val currentText = runCatching {
                            systemClipboard.primaryClip
                                ?.takeIf { it.itemCount > 0 }
                                ?.getItemAt(0)
                                ?.coerceToText(context)
                                ?.toString()
                        }.getOrNull()
                        if (currentText != null && committed.any { it.setupToken == currentText }) {
                            runCatching { systemClipboard.setPrimaryClip(ClipData.newPlainText("", "")) }
                        }
                        lastCopiedSetupToken = null
                        committed = emptyList()
                        recoveryAccounts = emptyList()
                        recoverySourceKeys = emptyList()
                        recoveryPendingKeys = emptyList()
                        recoveryCompletedWithTokens = false
                        committedSourceNamespace = null
                        status = "Одноразовые токены скрыты. Перенос завершён; повторное восстановление не требуется."
                    },
                ) {
                    Text("Я сохранил токены — скрыть и завершить")
                }
            }
            TextButton(
                enabled = !loading,
                onClick = {
                    val token = adminToken
                    runRequest {
                        if (token != null) api.logoutAdmin(token)
                        adminToken = null
                        recoveryPassword = ""
                        plans = emptyList()
                        selectedPlan = null
                        userOverrides = emptyMap()
                        editingUser = null
                        editingOverride = null
                        status = "Сеанс администратора завершён. Одноразовые токены остаются видимыми до закрытия экрана."
                    }
                },
            ) { Text("Завершить сеанс администратора") }
        }
        if (commitOutcomeUnknown && preview == null && recoverySourceKeys.isNotEmpty()) {
            Card(Modifier.fillMaxWidth()) {
                Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text("Восстановление результата", style = MaterialTheme.typography.titleSmall,
                        fontWeight = androidx.compose.ui.text.font.FontWeight.SemiBold)
                    Text(
                        "После перезапуска одноразовые токены не сохраняются в приложении. Войдите в аккаунт администратора и проверьте исходные записи. Если записи не найдены, можно вручную повторить исходный запрос с тем же ключом после повторного ввода пароля WDTT.",
                        style = MaterialTheme.typography.bodySmall,
                    )
                    if (!loading && adminToken != null && recoveryPanelUrl.isNotBlank()) {
                        OutlinedTextField(
                            value = recoveryPassword,
                            onValueChange = { recoveryPassword = it },
                            label = { Text("Пароль панели WDTT для повтора") },
                            modifier = Modifier.fillMaxWidth(),
                            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                            singleLine = true,
                            visualTransformation = PasswordVisualTransformation(),
                            enabled = !loading,
                        )
                        Button(
                            enabled = !loading && recoveryPassword.isNotEmpty() && recoveryPanelUsername.isNotBlank() &&
                                recoveryPlanId.isNotBlank() && recoverySourceKeys.isNotEmpty(),
                            onClick = { retryAmbiguousCommit() },
                        ) { Text("Повторить тот же импорт (тот же ключ)") }
                    }
                    Button(
                        enabled = !loading && adminToken != null && !committedSourceNamespace.isNullOrBlank() && recoveryPendingKeys.isNotEmpty(),
                        onClick = { recoverPendingTokens() },
                    ) { Text("Проверить импорт и восстановить токены (${recoveryPendingKeys.size})") }
                    if (canConfirmWdttRecovery(recoveryCompletedWithTokens, recoveryPendingKeys)) {
                        TextButton(
                            enabled = !loading,
                            onClick = {
                                recoverySourceKeys = emptyList()
                                recoveryPendingKeys = emptyList()
                                recoveryCompletedWithTokens = false
                                recoveryAccounts = emptyList()
                                recoveryNotFoundCount = 0
                                recoveryAlreadyActiveCount = 0
                                committedSourceNamespace = null
                                commitOutcomeUnknown = false
                                status = "Восстановление завершено. Продолжайте только если токены уже сохранены безопасным способом."
                            },
                        ) { Text("Токены уже сохранены — завершить") }
                    }
                }
            }
        }
    }
    val userBeingEdited = editingUser
    val overrideBeingEdited = editingOverride
    if (userBeingEdited != null && overrideBeingEdited != null) {
        WdttOverrideEditorDialog(
            user = userBeingEdited,
            plans = plans,
            defaultPlanName = selectedPlan?.name ?: "не выбран",
            initial = overrideBeingEdited,
            onDismiss = {
                editingUser = null
                editingOverride = null
            },
            onSave = { updated ->
                userOverrides = userOverrides + (updated.sourceFingerprint to updated)
                idempotencyKey = UUID.randomUUID().toString()
                commitOutcomeUnknown = false
                editingUser = null
                editingOverride = null
            },
        )
    }
}


private fun Context.findActivity(): Activity? {
    var current: Context = this
    while (current is ContextWrapper && current !is Activity) {
        current = current.baseContext
    }
    return current as? Activity
}

@Composable
private fun WdttPreviewUserRow(
    user: WdttImportPreviewUser,
    override: WdttImportUserOverride?,
    effectivePlanName: String,
    canEdit: Boolean,
    selected: Boolean,
    enabled: Boolean,
    locked: Boolean = false,
    onEdit: () -> Unit,
    onToggle: (Boolean) -> Unit,
) {
    val effectiveUsername = override?.username ?: user.username
    val effectiveExpiry = override?.expiresAt ?: user.expiresAt.orEmpty()
    val effectiveDeviceLimit = override?.targetDeviceLimit ?: user.targetDeviceLimit
    val effectiveQuotaBytes = override?.quotaBytes ?: user.quotaBytes
    Card(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Checkbox(checked = selected, onCheckedChange = onToggle, enabled = !locked && (enabled || selected))
                Column(Modifier.weight(1f)) {
                    Text(user.displayName.ifBlank { user.username.ifBlank { "Запись без имени" } },
                        style = MaterialTheme.typography.titleSmall)
                    Text(
                        if (effectiveUsername != user.username) "Логин: ${user.username} → $effectiveUsername"
                        else "Логин: $effectiveUsername",
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
                Text(if (user.importable) "Доступен" else "Проверка",
                    color = if (user.importable) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.error)
            }
            Text("Тариф назначения: $effectivePlanName")
            Text(
                "Устройства: ${user.boundDevices} привязано · исходный лимит ${user.sourceDeviceLimit} · новый лимит $effectiveDeviceLimit",
            )
            Text(
                "Доплата за дополнительные устройства: %.2f ₽/мес.".format(
                    Locale.ROOT,
                    user.extraDeviceMonthlyKopecks / 100.0,
                ),
            )
            Text("Квота: ${formatWdttQuota(user.quotaBytes)} → ${formatWdttQuota(effectiveQuotaBytes)}")
            Text(
                "Срок: ${user.expiresAt?.takeIf { it.isNotBlank() } ?: "бессрочно"} → ${effectiveExpiry.takeIf { it.isNotBlank() } ?: "бессрочно"}",
            )
            if (user.activeKnown) {
                Text(if (user.active) "Статус источника: активен" else "Статус источника: неактивен")
            } else {
                Text("Статус источника: не подтверждён")
            }
            if (user.trafficUsedKnown) {
                val usedGb = user.trafficUsedBytes / 1_000_000_000.0
                val quotaGb = user.quotaBytes / 1_000_000_000.0
                Text(
                    if (user.quotaBytes > 0) {
                        "Трафик источника: %.2f / %.2f GB".format(Locale.ROOT, usedGb, quotaGb)
                    } else {
                        "Использовано трафика источника: %.2f GB".format(Locale.ROOT, usedGb)
                    },
                )
            }
            if (user.maxDownMbps > 0.0 || user.maxUpMbps > 0.0) {
                val downloadCap = if (user.maxDownMbps > 0.0) "${user.maxDownMbps} Mbps" else "без ограничения"
                val uploadCap = if (user.maxUpMbps > 0.0) "${user.maxUpMbps} Mbps" else "без ограничения"
                Text("Скорость источника: ↓ $downloadCap · ↑ $uploadCap")
            }
            if (user.requiresPasswordReset) {
                Text(
                    "При первом входе потребуется сменить пароль.",
                    color = MaterialTheme.colorScheme.tertiary,
                    style = MaterialTheme.typography.bodySmall,
                )
            }
            TextButton(onClick = onEdit, enabled = !locked && user.importable && canEdit) {
                Text(if (canEdit) "Изменить параметры" else "Редактирование после обновления API")
            }
            user.warnings.forEach { Text("• $it", style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.error) }
        }
    }
}

private fun formatWdttQuota(bytes: Long): String =
    if (bytes <= 0L) "без ограничения"
    else "%.2f GB".format(Locale.ROOT, bytes / 1_000_000_000.0)


@Composable
private fun WdttOverrideEditorDialog(
    user: WdttImportPreviewUser,
    plans: List<WdttImportPlan>,
    defaultPlanName: String,
    initial: WdttImportUserOverride,
    onDismiss: () -> Unit,
    onSave: (WdttImportUserOverride) -> Unit,
) {
    var username by remember(user.sourceKey) { mutableStateOf(initial.username) }
    var planId by remember(user.sourceKey) { mutableStateOf(initial.planId) }
    var expiresAt by remember(user.sourceKey) { mutableStateOf(initial.expiresAt) }
    var deviceLimit by remember(user.sourceKey) { mutableStateOf(initial.targetDeviceLimit.toString()) }
    var quotaGb by remember(user.sourceKey) { mutableStateOf(formatWdttQuotaInput(initial.quotaBytes)) }
    var planMenu by remember { mutableStateOf(false) }
    var validationError by remember { mutableStateOf<String?>(null) }
    val context = LocalContext.current
    val chosenPlanName = plans.firstOrNull { it.id == planId }?.name
        ?: if (planId.isBlank()) "Общий тариф ($defaultPlanName)" else planId

    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Параметры переноса: ${user.username}") },
        text = {
            Column(
                modifier = Modifier.fillMaxWidth().heightIn(max = 480.dp).verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text("Исходные значения показаны в карточке; здесь задаются значения аккаунта AlexHost31.")
                OutlinedTextField(
                    value = username,
                    onValueChange = { username = it.lowercase(Locale.ROOT) },
                    label = { Text("Логин AlexHost31") },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth(),
                )
                TextButton(onClick = { planMenu = true }) {
                    Text("Тариф: $chosenPlanName")
                }
                DropdownMenu(expanded = planMenu, onDismissRequest = { planMenu = false }) {
                    DropdownMenuItem(
                        text = { Text("Использовать общий тариф ($defaultPlanName)") },
                        onClick = { planId = ""; planMenu = false },
                    )
                    plans.forEach { plan ->
                        DropdownMenuItem(
                            text = { Text(plan.name) },
                            onClick = { planId = plan.id; planMenu = false },
                        )
                    }
                }
                OutlinedTextField(
                    value = expiresAt,
                    onValueChange = { expiresAt = it },
                    label = { Text("Окончание UTC/RFC3339 (пусто — бессрочно)") },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth(),
                )
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    TextButton(onClick = {
                        val calendar = Calendar.getInstance(TimeZone.getTimeZone("UTC"))
                        runCatching {
                            java.time.OffsetDateTime.parse(expiresAt).toInstant().toEpochMilli()
                        }.getOrNull()?.let { calendar.timeInMillis = it }
                        DatePickerDialog(
                            context,
                            { _, year, month, day ->
                                expiresAt = "%04d-%02d-%02dT23:59:59Z".format(
                                    Locale.ROOT, year, month + 1, day,
                                )
                            },
                            calendar.get(Calendar.YEAR),
                            calendar.get(Calendar.MONTH),
                            calendar.get(Calendar.DAY_OF_MONTH),
                        ).show()
                    }) {
                        Text("Дата до конца дня UTC")
                    }
                    TextButton(onClick = { expiresAt = "" }) {
                        Text("Бессрочно")
                    }
                }
                OutlinedTextField(
                    value = deviceLimit,
                    onValueChange = { deviceLimit = it.filter(Char::isDigit).take(2) },
                    label = { Text("Лимит устройств") },
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth(),
                )
                OutlinedTextField(
                    value = quotaGb,
                    onValueChange = { value ->
                        val normalized = value.replace(',', '.')
                        val decimalIndex = normalized.indexOf('.')
                        quotaGb = normalized.filterIndexed { index, ch ->
                            ch.isDigit() || (ch == '.' && index == decimalIndex)
                        }.take(24)
                    },
                    label = { Text("Квота, GB (0 — без ограничения)") },
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth(),
                )
                Text(
                    "Трафик, идентификаторы устройств и исходные ограничения скорости сохраняются как метаданные. Устройства потребуется перепривязать.",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                validationError?.let {
                    Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
                }
            }
        },
        confirmButton = {
            TextButton(
                onClick = {
                    val parsedDeviceLimit = deviceLimit.toIntOrNull()
                    val parsedQuotaBytes = runCatching {
                        BigDecimal(quotaGb.trim())
                            .multiply(BigDecimal("1000000000"))
                            .longValueExact()
                    }.getOrNull()
                    if (parsedDeviceLimit == null || parsedQuotaBytes == null) {
                        validationError = "Проверьте лимит устройств и квоту."
                    } else if (parsedDeviceLimit < user.boundDevices) {
                        validationError = "Лимит устройств не может быть меньше уже привязанных устройств."
                    } else {
                        val candidate = WdttImportUserOverride(
                            sourceFingerprint = user.sourceKey,
                            username = username.trim(),
                            planId = planId,
                            expiresAt = expiresAt.trim(),
                            targetDeviceLimit = parsedDeviceLimit,
                            quotaBytes = parsedQuotaBytes,
                        )
                        val validation = runCatching {
                            validateWdttImportUserOverrides(listOf(user.sourceKey), listOf(candidate))
                        }
                        if (validation.isSuccess) onSave(candidate)
                        else validationError = "Проверьте логин, тариф, дату, лимит устройств и квоту."
                    }
                },
            ) {
                Text("Сохранить")
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) { Text("Отмена") }
        },
    )
}

private fun formatWdttQuotaInput(bytes: Long): String =
    if (bytes <= 0L) "0"
    else BigDecimal.valueOf(bytes).divide(BigDecimal("1000000000"), 9, java.math.RoundingMode.DOWN)
        .stripTrailingZeros().toPlainString()

@Composable
internal fun WdttImportWizardDialog(onDismiss: () -> Unit) {
    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(
            usePlatformDefaultWidth = false,
            dismissOnBackPress = false,
            dismissOnClickOutside = false,
        ),
    ) {
        Surface(
            modifier = Modifier.fillMaxWidth(0.96f).fillMaxSize(0.92f),
            shape = MaterialTheme.shapes.extraLarge,
            color = MaterialTheme.colorScheme.surface,
        ) {
            WdttImportWizard(onClose = onDismiss)
        }
    }
}


internal fun shouldRestoreWdttRecoveryAfterProcessDeath(
    recoveredTokensWereInMemory: Boolean,
    committedCount: Int,
    sourceKeys: List<String>,
): Boolean = recoveredTokensWereInMemory && committedCount == 0 && sourceKeys.isNotEmpty()

internal fun canConfirmWdttRecovery(
    recoveredTokensWereInMemory: Boolean,
    pendingKeys: List<String>,
): Boolean = recoveredTokensWereInMemory && pendingKeys.isEmpty()

