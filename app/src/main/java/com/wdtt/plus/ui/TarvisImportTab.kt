package com.wdtt.plus.ui

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.view.WindowManager
import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import com.wdtt.plus.AdminConsoleApi
import com.wdtt.plus.AdminConsolePlan
import com.wdtt.plus.AdminConsoleRegion
import com.wdtt.plus.AdminTarvisImportOperation
import com.wdtt.plus.TarvisImportPreview
import com.wdtt.plus.TarvisImportPreviewClient
import com.wdtt.plus.TarvisImportPreviewParser
import com.wdtt.plus.WdttTransferCodec
import java.io.ByteArrayOutputStream
import java.io.InputStream
import java.nio.ByteBuffer
import java.nio.charset.CharacterCodingException
import java.nio.charset.CodingErrorAction
import java.nio.charset.StandardCharsets
import java.text.DateFormat
import java.util.Date
import java.util.Locale
import java.util.UUID
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

private const val MAX_TARVIS_FILE_BYTES = 24_000_000

@Composable
fun TarvisImportTab(api: AdminConsoleApi, plans: List<AdminConsolePlan>) {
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
    val scope = rememberCoroutineScope()
    var selectedUri by remember { mutableStateOf<Uri?>(null) }
    var password by remember { mutableStateOf("") }
    var preview by remember { mutableStateOf<TarvisImportPreview?>(null) }
    var error by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var stagingBusy by remember { mutableStateOf(false) }
    var regions by remember { mutableStateOf(emptyList<AdminConsoleRegion>()) }
    var selectedRegionId by remember { mutableStateOf("") }
    var selectedPlanId by remember { mutableStateOf("") }
    var durationDaysText by remember { mutableStateOf("30") }
    var showRegionMenu by remember { mutableStateOf(false) }
    var showPlanMenu by remember { mutableStateOf(false) }
    var stagedOperation by remember { mutableStateOf<AdminTarvisImportOperation?>(null) }
    var stagingIdempotencyKey by rememberSaveable { mutableStateOf(newTarvisIdempotencyKey()) }

    val activePlans = plans.filter { it.isActive }
    val selectedRegion = regions.firstOrNull { it.id == selectedRegionId }
    val selectedPlan = activePlans.firstOrNull { it.id == selectedPlanId }

    LaunchedEffect(api) {
        try {
            regions = api.listRegions()
            if (selectedRegionId.isBlank()) selectedRegionId = regions.firstOrNull()?.id.orEmpty()
        } catch (failure: Exception) {
            if (failure is CancellationException) throw failure
            error = failure.message ?: "Не удалось загрузить список регионов."
        }
    }
    LaunchedEffect(activePlans) {
        if (selectedPlanId.isBlank() || activePlans.none { it.id == selectedPlanId }) {
            selectedPlanId = activePlans.firstOrNull()?.id.orEmpty()
        }
    }

    val documentPicker = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.OpenDocument(),
    ) { uri ->
        selectedUri = uri
        preview = null
        stagedOperation = null
        error = ""
        password = ""
    }

    Column(
        modifier = Modifier.fillMaxSize().padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Text("Импорт резервной копии TARVIS", style = MaterialTheme.typography.titleLarge)
        Text(
            "Выберите зашифрованный файл .wdtt. Файл расшифровывается только в памяти устройства; пароль и исходные ключи клиентов не сохраняются.",
            style = MaterialTheme.typography.bodyMedium,
        )
        OutlinedButton(
            onClick = { documentPicker.launch(arrayOf("*/*")) },
            enabled = !busy,
            modifier = Modifier.fillMaxWidth(),
        ) { Text(if (selectedUri == null) "Выбрать файл резервной копии" else "Выбрать другой файл") }

        selectedUri?.let {
            Text("Файл выбран", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            OutlinedTextField(
                value = password,
                onValueChange = { password = it },
                label = { Text("Пароль резервной копии") },
                modifier = Modifier.fillMaxWidth(),
                singleLine = true,
                visualTransformation = PasswordVisualTransformation(),
                enabled = !busy,
            )
            Button(
                onClick = {
                    val uri = selectedUri ?: return@Button
                    val secret = password.toCharArray()
                    password = ""
                    busy = true
                    error = ""
                    preview = null
                    stagedOperation = null
                    scope.launch {
                        try {
                            val parsedPreview = withContext(Dispatchers.IO) {
                                val encryptedBytes = readBoundedDocument(context, uri)
                                try {
                                    val encryptedDocument = decodeTarvisUtf8Strict(encryptedBytes)
                                    val decrypted = WdttTransferCodec.decryptServerBackup(encryptedDocument, secret)
                                    TarvisImportPreviewParser.parse(
                                        decrypted,
                                        System.currentTimeMillis() / 1000L,
                                    )
                                } finally {
                                    encryptedBytes.fill(0)
                                    secret.fill('\u0000')
                                }
                            }
                            preview = parsedPreview
                        } catch (failure: Exception) {
                            secret.fill('\u0000')
                            if (failure is CancellationException) throw failure
                            error = failure.message ?: "Не удалось прочитать резервную копию."
                        } finally {
                            busy = false
                        }
                    }
                },
                enabled = !busy && selectedUri != null && password.isNotEmpty(),
                modifier = Modifier.fillMaxWidth(),
            ) { Text(if (busy) "Проверка резервной копии..." else "Расшифровать и показать предпросмотр") }
        }

        if (busy) CircularProgressIndicator()
        if (error.isNotBlank()) {
            Text(error, color = MaterialTheme.colorScheme.error)
        }

        preview?.let { result ->
            Card(modifier = Modifier.fillMaxWidth()) {
                Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    Text("Источник: ${result.sourceHost}", style = MaterialTheme.typography.titleMedium)
                    Text("Создана: ${result.createdAt}")
                    Text("Клиентов: ${result.clients.size}")
                    Text("Активных: ${result.activeCount} · Истекших: ${result.expiredCount} · Отключённых: ${result.disabledCount}")
                }
            }
            Text(
                "Проверьте список клиентов. Следующий шаг отправит только очищенные метаданные в очередь; учётные записи и VPN-подключения на этом этапе ещё не создаются.",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.primary,
            )
            Card(modifier = Modifier.fillMaxWidth()) {
                Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text("Параметры импорта", style = MaterialTheme.typography.titleMedium)
                    Box {
                        OutlinedButton(
                            onClick = { showRegionMenu = true },
                            enabled = !busy && !stagingBusy && regions.isNotEmpty(),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Text(selectedRegion?.let { "${it.name} · ${it.countryCode}" } ?: "Выберите целевой регион")
                        }
                        DropdownMenu(expanded = showRegionMenu, onDismissRequest = { showRegionMenu = false }) {
                            regions.forEach { region ->
                                DropdownMenuItem(
                                    text = { Text("${region.name} · ${region.countryCode}") },
                                    onClick = { selectedRegionId = region.id; stagedOperation = null; showRegionMenu = false },
                                )
                            }
                        }
                    }
                    Box {
                        OutlinedButton(
                            onClick = { showPlanMenu = true },
                            enabled = !busy && !stagingBusy && activePlans.isNotEmpty(),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Text(selectedPlan?.name ?: "Выберите целевой тариф")
                        }
                        DropdownMenu(expanded = showPlanMenu, onDismissRequest = { showPlanMenu = false }) {
                            activePlans.forEach { plan ->
                                DropdownMenuItem(
                                    text = { Text(plan.name) },
                                    onClick = { selectedPlanId = plan.id; stagedOperation = null; showPlanMenu = false },
                                )
                            }
                        }
                    }
                    OutlinedTextField(
                        value = durationDaysText,
                        onValueChange = { durationDaysText = it.filter(Char::isDigit).take(4); stagedOperation = null },
                        label = { Text("Срок подписки, дней (1–3650)") },
                        modifier = Modifier.fillMaxWidth(),
                        singleLine = true,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                        enabled = !busy && !stagingBusy,
                    )
                    Button(
                        onClick = {
                            val resultPreview = preview ?: return@Button
                            val days = durationDaysText.toIntOrNull() ?: return@Button
                            val regionId = selectedRegionId
                            val planId = selectedPlanId
                            stagingBusy = true
                            error = ""
                            stagedOperation = null
                            scope.launch {
                                try {
                                    val requestFingerprint = tarvisImportRequestFingerprint(
                                        targetRegionId = regionId,
                                        targetPlanId = planId,
                                        durationDays = days,
                                        preview = resultPreview,
                                    )
                                    val requestKey = getOrCreateTarvisStagingIdempotencyKey(context, requestFingerprint)
                                    stagingIdempotencyKey = requestKey
                                    stagedOperation = api.stageTarvisImport(regionId, planId, days, requestKey, resultPreview)
                                } catch (failure: Exception) {
                                    if (failure is CancellationException) throw failure
                                    error = failure.message ?: "Не удалось поставить импорт в очередь."
                                } finally {
                                    stagingBusy = false
                                }
                            }
                        },
                        enabled = !busy && !stagingBusy && selectedRegion != null && selectedPlan != null &&
                            durationDaysText.toIntOrNull()?.let { it in 1..3650 } == true && result.clients.isNotEmpty(),
                        modifier = Modifier.fillMaxWidth(),
                    ) { Text(if (stagingBusy) "Отправка метаданных..." else "Поставить импорт в очередь") }
                    stagedOperation?.let { operation ->
                        Text("Операция создана: ${operation.operationId}", style = MaterialTheme.typography.bodySmall)
                        Text("Состояние: ${operation.state} · Клиентов: ${operation.clientCount}", style = MaterialTheme.typography.bodySmall)
                    }
                }
            }
            LazyColumn(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                items(result.clients, key = { it.rowId }) { client ->
                    TarvisImportClientCard(client)
                }
            }
        }
    }
}

@Composable
private fun TarvisImportClientCard(client: TarvisImportPreviewClient) {
    Card(modifier = Modifier.fillMaxWidth()) {
        Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(client.label.ifBlank { "Клиент без названия" }, style = MaterialTheme.typography.titleMedium)
            Text(
                when (client.accessStatus) {
                    "active" -> "Активен"
                    "expired" -> "Срок истёк"
                    else -> "Отключён"
                },
                color = if (client.accessStatus == "active") MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Text(
                if (client.neverExpires) "Срок: бессрочно"
                else "Окончание: ${formatImportExpiry(client.expiresAtUnix)}",
                style = MaterialTheme.typography.bodySmall,
            )
            Text("Трафик: ↓ ${formatImportBytes(client.downBytes)} · ↑ ${formatImportBytes(client.upBytes)}")
            if (client.quotaMode == "split") {
                val downloadQuota = client.downloadQuotaBytes?.let(::formatImportBytes) ?: "без лимита"
                val uploadQuota = client.uploadQuotaBytes?.let(::formatImportBytes) ?: "без лимита"
                if (client.downloadQuotaBytes != null || client.uploadQuotaBytes != null) {
                    Text("Раздельная квота: ↓ $downloadQuota · ↑ $uploadQuota")
                }
            } else {
                client.quotaBytes?.let { Text("Квота: ${formatImportBytes(it)}") }
            }
            if (client.downloadKbps > 0 || client.uploadKbps > 0) {
                Text("Скорость: ↓ ${client.downloadKbps} Кбит/с · ↑ ${client.uploadKbps} Кбит/с")
            }
        }
    }
}

private fun Context.findActivity(): Activity? {
    var current: Context = this
    while (current is ContextWrapper && current !is Activity) {
        current = current.baseContext
    }
    return current as? Activity
}

private class WipingByteArrayOutputStream : ByteArrayOutputStream() {
    fun wipe() {
        buf.fill(0)
        reset()
    }
}

private fun readBoundedDocument(context: Context, uri: Uri): ByteArray {
    val input = context.contentResolver.openInputStream(uri)
        ?: throw IllegalArgumentException("Не удалось открыть выбранный файл.")
    return input.use(::readBoundedTarvisStream)
}

internal fun readBoundedTarvisStream(input: InputStream): ByteArray {
    val output = WipingByteArrayOutputStream()
    val buffer = ByteArray(16 * 1024)
    try {
        var total = 0
        while (true) {
            val count = input.read(buffer)
            if (count < 0) break
            if (count == 0) continue
            total += count
            require(total <= MAX_TARVIS_FILE_BYTES) { "Файл резервной копии слишком большой." }
            output.write(buffer, 0, count)
        }
        require(total in 1..MAX_TARVIS_FILE_BYTES) { "Файл резервной копии пуст или слишком большой." }
        return output.toByteArray()
    } finally {
        // Clear both reusable read storage and the stream's internal copy on every exit path.
        buffer.fill(0)
        output.wipe()
    }
}

internal fun decodeTarvisUtf8Strict(bytes: ByteArray): String = try {
    StandardCharsets.UTF_8.newDecoder()
        .onMalformedInput(CodingErrorAction.REPORT)
        .onUnmappableCharacter(CodingErrorAction.REPORT)
        .decode(ByteBuffer.wrap(bytes))
        .toString()
} catch (_: CharacterCodingException) {
    throw IllegalArgumentException("Файл резервной копии содержит некорректный UTF-8.")
}

internal fun formatImportBytes(value: Long): String = when {
    value >= 1_000_000_000L -> "%.2f GB".format(Locale.ROOT, value / 1_000_000_000.0)
    value >= 1_000_000L -> "%.2f MB".format(Locale.ROOT, value / 1_000_000.0)
    else -> "$value B"
}

internal fun formatImportExpiry(unixSeconds: Long?): String =
    unixSeconds?.let {
        DateFormat.getDateTimeInstance(DateFormat.MEDIUM, DateFormat.SHORT).format(Date(it * 1_000L))
    } ?: "не указано"



private const val TARVIS_STAGING_PREFERENCES = "tarvis_import_staging"
private const val TARVIS_STAGING_KEY_PREFIX = "key_"
private const val TARVIS_STAGING_USED_PREFIX = "used_"
private const val TARVIS_STAGING_KEY_CACHE_LIMIT = 32

/**
 * Persist the idempotency key before the network request. Re-selecting and
 * decrypting the same backup after process death recreates the same request
 * fingerprint and therefore reuses the same server idempotency key.
 */
internal fun getOrCreateTarvisStagingIdempotencyKey(context: Context, requestFingerprint: String): String {
    require(requestFingerprint.matches(Regex("^[0-9a-f]{64}$")))
    val preferences = context.applicationContext.getSharedPreferences(
        TARVIS_STAGING_PREFERENCES,
        Context.MODE_PRIVATE,
    )
    val keyName = TARVIS_STAGING_KEY_PREFIX + requestFingerprint
    val usedName = TARVIS_STAGING_USED_PREFIX + requestFingerprint
    val existing = preferences.getString(keyName, null)
    if (existing != null && existing.matches(Regex("^tarvis-[0-9a-fA-F-]{36}$"))) {
        check(preferences.edit().putLong(usedName, System.currentTimeMillis()).commit()) {
            "Не удалось сохранить состояние безопасного повтора импорта."
        }
        return existing
    }

    val created = newTarvisIdempotencyKey()
    check(preferences.edit()
        .putString(keyName, created)
        .putLong(usedName, System.currentTimeMillis())
        .commit()) {
        "Не удалось сохранить состояние безопасного повтора импорта."
    }

    val cachedFingerprints = preferences.all.keys
        .filter { it.startsWith(TARVIS_STAGING_KEY_PREFIX) }
        .map { it.removePrefix(TARVIS_STAGING_KEY_PREFIX) }
    if (cachedFingerprints.size > TARVIS_STAGING_KEY_CACHE_LIMIT) {
        val stale = cachedFingerprints
            .filter { it != requestFingerprint }
            .sortedBy { preferences.getLong(TARVIS_STAGING_USED_PREFIX + it, 0L) }
            .take(cachedFingerprints.size - TARVIS_STAGING_KEY_CACHE_LIMIT)
        if (stale.isNotEmpty()) {
            val edit = preferences.edit()
            stale.forEach {
                edit.remove(TARVIS_STAGING_KEY_PREFIX + it)
                edit.remove(TARVIS_STAGING_USED_PREFIX + it)
            }
            check(edit.commit()) { "Не удалось обновить хранилище повторов импорта." }
        }
    }
    return created
}

private fun newTarvisIdempotencyKey(): String = "tarvis-${UUID.randomUUID()}"
