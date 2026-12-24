package com.wdtt.plus.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.weight
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import com.wdtt.plus.AccountSummary
import java.math.BigDecimal

internal fun formatAccountSpeedLimit(mbps: Double?): String = when {
    mbps == null || !mbps.isFinite() || mbps < 0.0 -> "Неизвестно"
    mbps == 0.0 -> "без ограничений"
    else -> BigDecimal.valueOf(mbps).stripTrailingZeros().toPlainString().replace('.', ',') + " Мбит/с"
}

@Composable
internal fun AccountSpeedLimitCard(
    summary: AccountSummary?,
    username: String?,
    loading: Boolean,
    error: String?,
    onLogin: () -> Unit,
    onLogout: () -> Unit,
) {
    Card(
        modifier = Modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainer),
    ) {
        Column(
            modifier = Modifier.fillMaxWidth().padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text("VPN1 · ограничение скорости", style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
            if (username.isNullOrBlank()) {
                Text(
                    "Войдите в личный кабинет, чтобы увидеть лимит, заданный тарифом или администратором.",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            } else {
                Text(username, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                Text(
                    if (summary == null) "Данные лимита пока недоступны" else formatAccountSpeedLimit(summary.maxClientMbps),
                    style = MaterialTheme.typography.headlineSmall,
                    fontWeight = FontWeight.SemiBold,
                )
                Text(
                    if (summary?.maxClientMbps == null) "Ограничение не задано или не получено от сервера."
                    else "Настроенное значение аккаунта. Серверное применение зависит от синхронизации с VPN-локацией.",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            if (!error.isNullOrBlank()) {
                Text(error, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error)
            }
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                if (username.isNullOrBlank()) {
                    Button(onClick = onLogin, enabled = !loading) { Text(if (loading) "Загрузка…" else "Войти в аккаунт") }
                } else {
                    OutlinedButton(onClick = onLogout, enabled = !loading) { Text("Выйти") }
                }
            }
        }
    }
}

@Composable
internal fun AccountLoginDialog(
    busy: Boolean,
    error: String?,
    onDismiss: () -> Unit,
    onLogin: (String, String) -> Unit,
) {
    var username by rememberSaveable { mutableStateOf("") }
    var password by rememberSaveable { mutableStateOf("") }
    AlertDialog(
        onDismissRequest = { if (!busy) onDismiss() },
        title = { Text("Вход в личный кабинет") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                OutlinedTextField(
                    value = username,
                    onValueChange = { username = it.take(64) },
                    label = { Text("Логин") },
                    singleLine = true,
                    enabled = !busy,
                    modifier = Modifier.fillMaxWidth(),
                )
                OutlinedTextField(
                    value = password,
                    onValueChange = { password = it.take(72) },
                    label = { Text("Пароль") },
                    singleLine = true,
                    enabled = !busy,
                    visualTransformation = PasswordVisualTransformation(),
                    modifier = Modifier.fillMaxWidth(),
                )
                if (!error.isNullOrBlank()) {
                    Text(error, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
                }
            }
        },
        confirmButton = {
            Button(
                enabled = !busy && username.isNotBlank() && password.isNotEmpty(),
                onClick = { onLogin(username.trim(), password) },
            ) { Text(if (busy) "Входим…" else "Войти") }
        },
        dismissButton = { TextButton(enabled = !busy, onClick = onDismiss) { Text("Отмена") } },
    )
}
