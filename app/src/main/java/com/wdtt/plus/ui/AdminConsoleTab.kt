package com.wdtt.plus.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Divider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.ScrollableTabRow
import androidx.compose.material3.Switch
import androidx.compose.material3.Tab
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import com.wdtt.plus.AdminConsoleAccount
import com.wdtt.plus.AdminConsoleAddon
import com.wdtt.plus.AdminConsoleAccountAddon
import com.wdtt.plus.AdminConsoleApi
import com.wdtt.plus.AdminConsolePlan
import com.wdtt.plus.AdminConsoleSubscription
import java.math.BigDecimal
import java.util.UUID
import kotlinx.coroutines.launch

private sealed class AdminDialog {
    data object CreateAccount : AdminDialog()
    data class EditLimits(val account: AdminConsoleAccount) : AdminDialog()
    data class ResetPassword(val account: AdminConsoleAccount) : AdminDialog()
    data class AssignPlan(val account: AdminConsoleAccount) : AdminDialog()
    data class EditSubscription(val account: AdminConsoleAccount) : AdminDialog()
    data class AssignAddon(val account: AdminConsoleAccount) : AdminDialog()
    data class AccountAddons(val account: AdminConsoleAccount, val addons: List<AdminConsoleAccountAddon>) : AdminDialog()
    data class ConfirmRevokeAddon(val account: AdminConsoleAccount, val addon: AdminConsoleAccountAddon) : AdminDialog()
    data class ConfirmToggleAccount(val account: AdminConsoleAccount) : AdminDialog()
    data class ConfirmArchivePlan(val plan: AdminConsolePlan) : AdminDialog()
    data class ConfirmArchiveAddon(val addon: AdminConsoleAddon) : AdminDialog()
    data object CreatePlan : AdminDialog()
    data class EditPlan(val plan: AdminConsolePlan) : AdminDialog()
    data object CreateAddon : AdminDialog()
    data class EditAddon(val addon: AdminConsoleAddon) : AdminDialog()
}

@Composable
fun AdminConsoleTab() {
    val context = LocalContext.current
    val api = remember { AdminConsoleApi(context) }
    val scope = rememberCoroutineScope()
    var username by rememberSaveable { mutableStateOf("") }
    var password by remember { mutableStateOf("") }
    var authorized by rememberSaveable { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf("") }
    var query by rememberSaveable { mutableStateOf("") }
    var section by rememberSaveable { mutableStateOf(0) }
    var accounts by remember { mutableStateOf(emptyList<AdminConsoleAccount>()) }
    var plans by remember { mutableStateOf(emptyList<AdminConsolePlan>()) }
    var addons by remember { mutableStateOf(emptyList<AdminConsoleAddon>()) }
    var dialog by remember { mutableStateOf<AdminDialog?>(null) }

    fun runAction(action: suspend () -> Unit) {
        scope.launch {
            busy = true
            error = ""
            try {
                action()
            } catch (failure: Exception) {
                error = failure.message ?: "Операция не выполнена."
            } finally {
                busy = false
            }
        }
    }

    fun refresh() = runAction {
        accounts = api.listAccounts(query)
        plans = api.listPlans()
        addons = api.listAddons()
    }

    if (!authorized) {
        Column(
            modifier = Modifier.fillMaxSize().padding(20.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
            horizontalAlignment = Alignment.CenterHorizontally
        ) {
            Spacer(Modifier.height(18.dp))
            Text("Администрирование AlexHost31", style = MaterialTheme.typography.headlineSmall)
            Text(
                "Войдите под учётной записью с ролью администратора. Роль проверяется центральным сервером; локальный режим «Я — админ» сам по себе прав не даёт.",
                style = MaterialTheme.typography.bodyMedium
            )
            OutlinedTextField(username, { username = it }, label = { Text("Логин администратора") }, modifier = Modifier.fillMaxWidth(), singleLine = true)
            OutlinedTextField(password, { password = it }, label = { Text("Пароль") }, modifier = Modifier.fillMaxWidth(), singleLine = true, visualTransformation = PasswordVisualTransformation())
            if (error.isNotBlank()) Text(error, color = MaterialTheme.colorScheme.error)
            Button(
                onClick = {
                    runAction {
                        api.login(username, password)
                        password = ""
                        authorized = true
                        accounts = api.listAccounts()
                        plans = api.listPlans()
                        addons = api.listAddons()
                    }
                },
                enabled = !busy && username.isNotBlank() && password.isNotBlank(),
                modifier = Modifier.fillMaxWidth()
            ) { Text(if (busy) "Проверка..." else "Войти") }
            if (busy) CircularProgressIndicator()
        }
        return
    }

    Column(modifier = Modifier.fillMaxSize().padding(horizontal = 12.dp, vertical = 8.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Column(modifier = Modifier.weight(1f)) {
                Text("Панель администратора", style = MaterialTheme.typography.titleLarge)
                Text("Центральный Account API", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            TextButton(onClick = {
                api.logout()
                authorized = false
                accounts = emptyList()
                plans = emptyList()
                addons = emptyList()
            }) { Text("Выйти") }
            OutlinedButton(onClick = { refresh() }, enabled = !busy) { Text("Обновить") }
        }
        ScrollableTabRow(selectedTabIndex = section) {
            listOf("Клиенты", "Тарифы", "Доп. услуги").forEachIndexed { index, label ->
                Tab(selected = section == index, onClick = { section = index }, text = { Text(label) })
            }
        }
        if (error.isNotBlank()) {
            Text(error, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(vertical = 6.dp))
        }
        if (busy) LinearProgressIndicatorCompat()
        when (section) {
            0 -> {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                    OutlinedTextField(query, { query = it }, label = { Text("Поиск клиента") }, modifier = Modifier.weight(1f), singleLine = true)
                    Button(onClick = { refresh() }, enabled = !busy) { Text("Найти") }
                }
                Button(onClick = { dialog = AdminDialog.CreateAccount }, modifier = Modifier.fillMaxWidth(), enabled = !busy) {
                    Text("Создать клиента")
                }
                LazyColumn(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    items(accounts, key = { it.id }) { account ->
                        AdminAccountCard(
                            account = account,
                            busy = busy,
                            onLimits = { dialog = AdminDialog.EditLimits(account) },
                            onPassword = { dialog = AdminDialog.ResetPassword(account) },
                            onAssignPlan = { dialog = AdminDialog.AssignPlan(account) },
                            onEditSubscription = { dialog = AdminDialog.EditSubscription(account) },
                            onAssignAddon = { dialog = AdminDialog.AssignAddon(account) },
                            onViewAddons = {
                                runAction { dialog = AdminDialog.AccountAddons(account, api.listAccountAddons(account.id)) }
                            },
                            onToggleActive = { dialog = AdminDialog.ConfirmToggleAccount(account) },
                        )
                    }
                }
            }
            1 -> {
                Button(onClick = { dialog = AdminDialog.CreatePlan }, modifier = Modifier.fillMaxWidth(), enabled = !busy) {
                    Text("Создать тариф")
                }
                LazyColumn(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    items(plans, key = { it.id }) { plan ->
                        Card(modifier = Modifier.fillMaxWidth()) {
                            Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                Text(plan.name, style = MaterialTheme.typography.titleMedium)
                                Text("ID: ${plan.id} · ${formatRub(plan.monthlyPriceKopecks)} ₽/мес")
                                Text("Трафик: ${plan.trafficQuotaBytes?.let(::formatBytes) ?: "без лимита"} · Скорость: ${plan.maxClientMbps?.let { "${it.toString().removeSuffix(".0")} Мбит/с" } ?: "по умолчанию"}")
                                Text("Устройства: 5 включено, максимум 50; доп. устройство 20 ₽/мес")
                                Text(if (plan.isActive) "Активен" else "Архив", color = MaterialTheme.colorScheme.onSurfaceVariant)
                                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    OutlinedButton(onClick = { dialog = AdminDialog.EditPlan(plan) }, enabled = !busy) { Text("Изменить") }
                                    OutlinedButton(onClick = { dialog = AdminDialog.ConfirmArchivePlan(plan) }, enabled = !busy && plan.isActive) { Text("В архив") }
                                }
                            }
                        }
                    }
                }
            }
            else -> {
                Button(onClick = { dialog = AdminDialog.CreateAddon }, modifier = Modifier.fillMaxWidth(), enabled = !busy) {
                    Text("Создать дополнительную услугу")
                }
                LazyColumn(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    items(addons, key = { it.id }) { addon ->
                        Card(modifier = Modifier.fillMaxWidth()) {
                            Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                Text(addon.name, style = MaterialTheme.typography.titleMedium)
                                Text("${addon.description} · ${formatRub(addon.priceKopecks)} ₽ / ${addon.billingPeriodDays} дн.")
                                Text("ID: ${addon.id} · ${if (addon.isActive) "Активна" else "В архиве"}")
                                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    OutlinedButton(onClick = { dialog = AdminDialog.EditAddon(addon) }, enabled = !busy) { Text("Изменить") }
                                    OutlinedButton(onClick = { dialog = AdminDialog.ConfirmArchiveAddon(addon) }, enabled = !busy && addon.isActive) { Text("В архив") }
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    when (val current = dialog) {
        is AdminDialog.CreateAccount -> CreateAccountDialog(
            onDismiss = { dialog = null },
            onCreate = { name, secret ->
                runAction { api.createAccount(name, secret); accounts = api.listAccounts(query); dialog = null }
            }
        )
        is AdminDialog.EditLimits -> EditLimitsDialog(
            account = current.account,
            onDismiss = { dialog = null },
            onSave = { name, quota, speed, devices, clearQuota, clearSpeed ->
                runAction {
                    api.updateAccount(current.account.id, username = name, trafficQuotaBytes = quota, maxClientMbps = speed,
                        maxActiveDevices = devices, clearTrafficQuota = clearQuota, clearSpeedLimit = clearSpeed)
                    accounts = api.listAccounts(query); dialog = null
                }
            }
        )
        is AdminDialog.ResetPassword -> ResetPasswordDialog(
            account = current.account,
            onDismiss = { dialog = null },
            onSave = { secret, revoke ->
                runAction { api.resetPassword(current.account.id, secret, revoke); dialog = null }
            }
        )
        is AdminDialog.AssignPlan -> AssignPlanDialog(
            plans = plans.filter { it.isActive },
            onDismiss = { dialog = null },
            onAssign = { planId, days, autoRenew, quota ->
                runAction {
                    api.assignPlan(current.account.id, planId, days, autoRenew, quota)
                    accounts = api.listAccounts(query); dialog = null
                }
            }
        )
        is AdminDialog.EditSubscription -> EditSubscriptionDialog(
            account = current.account,
            onDismiss = { dialog = null },
            onSave = { status, endsAt, autoRenew, quota ->
                val subscriptionId = current.account.subscriptionId
                if (subscriptionId == null) error = "У клиента нет действующей подписки для редактирования."
                else runAction {
                    api.updateSubscription(subscriptionId, status, endsAt, autoRenew, quota)
                    accounts = api.listAccounts(query); dialog = null
                }
            }
        )
        is AdminDialog.AssignAddon -> AssignAddonDialog(
            addons = addons.filter { it.isActive },
            onDismiss = { dialog = null },
            onAssign = { addonId, charge ->
                runAction {
                    api.assignAddon(current.account.id, addonId, UUID.randomUUID().toString(), charge)
                    dialog = null
                }
            }
        )
        is AdminDialog.AccountAddons -> AlertDialog(
            onDismissRequest = { dialog = null },
            title = { Text("Услуги клиента: ${current.account.username}") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    if (current.addons.isEmpty()) Text("Назначенных услуг пока нет.")
                    current.addons.forEach { assigned ->
                        Card {
                            Column(Modifier.padding(10.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                Text(assigned.name, style = MaterialTheme.typography.titleSmall)
                                Text("Статус: ${assigned.status} · ${formatRub(assigned.priceKopecks)} ₽")
                                Text("Срок: ${assigned.startsAt} — ${assigned.endsAt ?: "без даты"}")
                                OutlinedButton(
                                    onClick = { dialog = AdminDialog.ConfirmRevokeAddon(current.account, assigned) },
                                    enabled = !busy && assigned.status !in setOf("revoked", "cancelled")
                                ) { Text("Отозвать услугу") }
                            }
                        }
                    }
                }
            },
            confirmButton = { TextButton(onClick = { dialog = null }) { Text("Закрыть") } }
        )
        is AdminDialog.ConfirmRevokeAddon -> AlertDialog(
            onDismissRequest = { dialog = null },
            title = { Text("Отозвать услугу?") },
            text = { Text("Услуга «${current.addon.name}» будет отозвана у клиента ${current.account.username}.") },
            confirmButton = {
                Button(onClick = {
                    runAction {
                        api.revokeAddon(current.account.id, current.addon.id)
                        dialog = AdminDialog.AccountAddons(current.account, api.listAccountAddons(current.account.id))
                    }
                }, enabled = !busy) { Text("Отозвать") }
            },
            dismissButton = { TextButton(onClick = { runAction { dialog = AdminDialog.AccountAddons(current.account, api.listAccountAddons(current.account.id)) } }) { Text("Отмена") } }
        )
        is AdminDialog.ConfirmToggleAccount -> AlertDialog(
            onDismissRequest = { dialog = null },
            title = { Text(if (current.account.active) "Отключить аккаунт?" else "Включить аккаунт?") },
            text = { Text(if (current.account.active) "Аккаунт ${current.account.username} будет деактивирован. История платежей и подписок сохранится." else "Аккаунт ${current.account.username} снова станет активным.") },
            confirmButton = {
                Button(onClick = {
                    runAction {
                        api.updateAccount(current.account.id, active = !current.account.active)
                        accounts = api.listAccounts(query)
                        dialog = null
                    }
                }, enabled = !busy) { Text(if (current.account.active) "Отключить" else "Включить") }
            },
            dismissButton = { TextButton(onClick = { dialog = null }) { Text("Отмена") } }
        )
        is AdminDialog.ConfirmArchivePlan -> AlertDialog(
            onDismissRequest = { dialog = null },
            title = { Text("Архивировать тариф?") },
            text = { Text("Тариф «${current.plan.name}» перестанет быть доступен для новых назначений. Существующие подписки не удаляются.") },
            confirmButton = {
                Button(onClick = {
                    runAction { api.deactivatePlan(current.plan.id); plans = api.listPlans(); dialog = null }
                }, enabled = !busy) { Text("В архив") }
            },
            dismissButton = { TextButton(onClick = { dialog = null }) { Text("Отмена") } }
        )
        is AdminDialog.ConfirmArchiveAddon -> AlertDialog(
            onDismissRequest = { dialog = null },
            title = { Text("Архивировать услугу?") },
            text = { Text("Услуга «${current.addon.name}» перестанет быть доступна для новых назначений.") },
            confirmButton = {
                Button(onClick = {
                    runAction { api.deactivateAddon(current.addon.id); addons = api.listAddons(); dialog = null }
                }, enabled = !busy) { Text("В архив") }
            },
            dismissButton = { TextButton(onClick = { dialog = null }) { Text("Отмена") } }
        )
        is AdminDialog.CreatePlan -> PlanEditorDialog(
            plan = null, onDismiss = { dialog = null },
            onSave = { plan -> runAction { api.createPlan(plan); plans = api.listPlans(); dialog = null } }
        )
        is AdminDialog.EditPlan -> PlanEditorDialog(
            plan = current.plan, onDismiss = { dialog = null },
            onSave = { plan -> runAction { api.updatePlan(plan); plans = api.listPlans(); dialog = null } }
        )
        is AdminDialog.CreateAddon -> AddonEditorDialog(
            addon = null, onDismiss = { dialog = null },
            onSave = { addon -> runAction { api.createAddon(addon); addons = api.listAddons(); dialog = null } }
        )
        is AdminDialog.EditAddon -> AddonEditorDialog(
            addon = current.addon, onDismiss = { dialog = null },
            onSave = { addon -> runAction { api.updateAddon(addon); addons = api.listAddons(); dialog = null } }
        )
        null -> Unit
    }
}

@Composable
private fun AdminAccountCard(
    account: AdminConsoleAccount,
    busy: Boolean,
    onLimits: () -> Unit,
    onPassword: () -> Unit,
    onAssignPlan: () -> Unit,
    onEditSubscription: () -> Unit,
    onAssignAddon: () -> Unit,
    onViewAddons: () -> Unit,
    onToggleActive: () -> Unit,
) {
    Card(modifier = Modifier.fillMaxWidth()) {
        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(account.username, style = MaterialTheme.typography.titleMedium, modifier = Modifier.weight(1f))
                Text(if (account.active) "Активен" else "Отключён", color = if (account.active) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.error)
            }
            Text("Баланс: ${formatRub(account.balanceKopecks)} ₽ · Устройства: ${account.activeDevices}/${account.maxActiveDevices}")
            Text("Тариф: ${account.planName ?: "не назначен"} · Статус: ${account.subscriptionStatus ?: "нет подписки"}")
            Text("Трафик: ${formatBytes(account.trafficUsedBytes)} / ${account.trafficQuotaBytes?.let(::formatBytes) ?: "без лимита"}")
            account.maxClientMbps?.let { Text("Ограничение скорости: ${it.toString().removeSuffix(".0")} Мбит/с") }
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                OutlinedButton(onClick = onAssignPlan, enabled = !busy) { Text("Назначить тариф") }
                OutlinedButton(onClick = onLimits, enabled = !busy) { Text("Лимиты") }
            }
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                OutlinedButton(onClick = onPassword, enabled = !busy) { Text("Пароль") }
                OutlinedButton(onClick = onEditSubscription, enabled = !busy && account.subscriptionId != null) { Text("Подписка") }
                OutlinedButton(onClick = onAssignAddon, enabled = !busy) { Text("Назначить услугу") }
                OutlinedButton(onClick = onViewAddons, enabled = !busy) { Text("Услуги клиента") }
            }
            TextButton(onClick = onToggleActive, enabled = !busy) {
                Text(if (account.active) "Отключить аккаунт" else "Включить аккаунт")
            }
        }
    }
}

@Composable
private fun CreateAccountDialog(onDismiss: () -> Unit, onCreate: (String,String) -> Unit) {
    var username by remember { mutableStateOf("") }
    var password by remember { mutableStateOf("") }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Новый клиент") },
        text = { Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedTextField(username,{username=it},label={Text("Логин")},singleLine=true)
            OutlinedTextField(password,{password=it},label={Text("Пароль (не менее 12 символов)")},visualTransformation=PasswordVisualTransformation(),singleLine=true)
        } },
        confirmButton = { Button(onClick={onCreate(username,password)},enabled=username.isNotBlank()&&password.length>=12){Text("Создать")} },
        dismissButton = { TextButton(onClick=onDismiss){Text("Отмена")} }
    )
}

@Composable
private fun EditLimitsDialog(account: AdminConsoleAccount,onDismiss:()->Unit,onSave:(String,Long?,Double?,Int,Boolean,Boolean)->Unit) {
    var username by remember(account.id) { mutableStateOf(account.username) }
    var quota by remember(account.id) { mutableStateOf(account.trafficQuotaBytes?.let { (it/1_000_000_000L).toString() }.orEmpty()) }
    var speed by remember(account.id) { mutableStateOf(account.maxClientMbps?.toString().orEmpty()) }
    var devices by remember(account.id) { mutableStateOf(account.maxActiveDevices.toString()) }
    var clearQuota by remember(account.id) { mutableStateOf(false) }
    var clearSpeed by remember(account.id) { mutableStateOf(false) }
    AlertDialog(
        onDismissRequest=onDismiss,title={Text("Лимиты и данные клиента")},
        text={Column(verticalArrangement=Arrangement.spacedBy(8.dp)){
            OutlinedTextField(username,{username=it},label={Text("Логин")},singleLine=true)
            OutlinedTextField(quota,{quota=it},label={Text("Квота трафика, GB")},singleLine=true,enabled=!clearQuota)
            Row(verticalAlignment=Alignment.CenterVertically){Checkbox(clearQuota,{clearQuota=it});Text("Снять индивидуальную квоту")}
            OutlinedTextField(speed,{speed=it},label={Text("Скорость, Мбит/с (0,1–1000)")},singleLine=true,enabled=!clearSpeed)
            Row(verticalAlignment=Alignment.CenterVertically){Checkbox(clearSpeed,{clearSpeed=it});Text("Снять индивидуальное ограничение скорости")}
            OutlinedTextField(devices,{devices=it},label={Text("Максимум устройств (1–50)")},singleLine=true)
        }},
        confirmButton={Button(onClick={
            val q=quota.takeIf { it.isNotBlank() }?.toLongOrNull()
            val s=speed.takeIf { it.isNotBlank() }?.replace(',', '.')?.toDoubleOrNull()
            val d=devices.toIntOrNull()
            if((clearQuota||q!=null&&q>=0)&&(clearSpeed||s!=null&&s>=0.1&&s<=1000.0)&&d!=null&&d in 1..50)
                onSave(username,q?.times(1_000_000_000L),s,d,clearQuota,clearSpeed)
        },enabled=(clearQuota||quota.isBlank()||quota.toLongOrNull()?.let{it>=0}==true)&&
            (clearSpeed||speed.isBlank()||speed.replace(',', '.').toDoubleOrNull()?.let{it>=0.1}==true)&&devices.toIntOrNull()?.let { it in 1..50 } == true){Text("Сохранить")}},
        dismissButton={TextButton(onClick=onDismiss){Text("Отмена")}}
    )
}

@Composable
private fun ResetPasswordDialog(account:AdminConsoleAccount,onDismiss:()->Unit,onSave:(String,Boolean)->Unit) {
    var password by remember { mutableStateOf("") }
    var revoke by remember { mutableStateOf(true) }
    AlertDialog(onDismissRequest=onDismiss,title={Text("Сменить пароль: ${account.username}")},
        text={Column(verticalArrangement=Arrangement.spacedBy(8.dp)){
            OutlinedTextField(password,{password=it},label={Text("Новый пароль, минимум 12 символов")},visualTransformation=PasswordVisualTransformation())
            Row(verticalAlignment=Alignment.CenterVertically){Checkbox(revoke,{revoke=it});Text("Завершить все активные сессии")}
        }},
        confirmButton={Button(onClick={onSave(password,revoke)},enabled=password.length>=12){Text("Сменить пароль")}},
        dismissButton={TextButton(onClick=onDismiss){Text("Отмена")}}
    )
}

@Composable
private fun AssignPlanDialog(plans:List<AdminConsolePlan>,onDismiss:()->Unit,onAssign:(String,Int,Boolean,Long?)->Unit) {
    var selected by remember(plans) { mutableStateOf(plans.firstOrNull()?.id.orEmpty()) }
    var days by remember { mutableStateOf("30") }
    var autoRenew by remember { mutableStateOf(true) }
    var expanded by remember { mutableStateOf(false) }
    var quota by remember { mutableStateOf("") }
    AlertDialog(onDismissRequest=onDismiss,title={Text("Назначить тариф")},
        text={Column(verticalArrangement=Arrangement.spacedBy(8.dp)){
            if(plans.isEmpty()) Text("Нет активных тарифов. Сначала создайте тариф.")
            Box {
                OutlinedButton(onClick = { expanded = true }, enabled = plans.isNotEmpty()) {
                    Text(plans.firstOrNull { it.id == selected }?.name ?: "Выберите тариф")
                }
                DropdownMenu(expanded = expanded, onDismissRequest = { expanded = false }) {
                    plans.forEach { plan ->
                        DropdownMenuItem(
                            text = { Text(plan.name) },
                            onClick = {
                                selected = plan.id
                                expanded = false
                            }
                        )
                    }
                }
            }
            OutlinedTextField(days,{days=it},label={Text("Срок, дней")},singleLine=true)
            OutlinedTextField(quota,{quota=it},label={Text("Квота, GB (пусто — из тарифа)")},singleLine=true)
            Row(verticalAlignment=Alignment.CenterVertically){Checkbox(autoRenew,{autoRenew=it});Text("Автопродление")}
        }},
        confirmButton={Button(onClick={
            val duration=days.toIntOrNull();val q=quota.takeIf{it.isNotBlank()}?.toLongOrNull()
            if(duration!=null&&duration in 1..3650&&(quota.isBlank()||q!=null&&q>=0))onAssign(selected,duration,autoRenew,q?.times(1_000_000_000L))
        },enabled=plans.isNotEmpty()&&days.toIntOrNull()?.let { it in 1..3650 } == true){Text("Назначить")}},
        dismissButton={TextButton(onClick=onDismiss){Text("Отмена")}}
    )
}

@Composable
private fun EditSubscriptionDialog(account:AdminConsoleAccount,onDismiss:()->Unit,onSave:(String,String?,Boolean,Long?)->Unit) {
    var status by remember(account.id) { mutableStateOf(account.subscriptionStatus ?: "active") }
    var endsAt by remember(account.id) { mutableStateOf(account.subscriptionEndsAt.orEmpty()) }
    var autoRenew by remember(account.id) { mutableStateOf(account.autoRenew) }
    var quota by remember { mutableStateOf(account.trafficQuotaBytes?.toString() ?: "") }
    AlertDialog(onDismissRequest=onDismiss,title={Text("Редактировать подписку")},
        text={Column(verticalArrangement=Arrangement.spacedBy(8.dp)){
            OutlinedTextField(status,{status=it},label={Text("Статус: trial / active / past_due / expired / cancelled")})
            OutlinedTextField(endsAt,{endsAt=it},label={Text("Окончание ISO-8601 (пусто — без даты)")})
            OutlinedTextField(quota,{quota=it},label={Text("Квота, байт (пусто — без ограничения)")})
            Row(verticalAlignment=Alignment.CenterVertically){Checkbox(autoRenew,{autoRenew=it});Text("Автопродление")}
        }},
        confirmButton={Button(onClick={
            val q=quota.takeIf{it.isNotBlank()}?.toLongOrNull()
            if(status in setOf("trial","active","past_due","expired","cancelled")&&(quota.isBlank()||q!=null&&q>=0))
                onSave(status,endsAt.takeIf{it.isNotBlank()},autoRenew,q)
        }){Text("Сохранить")}},
        dismissButton={TextButton(onClick=onDismiss){Text("Отмена")}}
    )
}

@Composable
private fun AssignAddonDialog(addons:List<AdminConsoleAddon>,onDismiss:()->Unit,onAssign:(String,Boolean)->Unit) {
    var selected by remember(addons) { mutableStateOf(addons.firstOrNull()?.id.orEmpty()) }
    var expanded by remember { mutableStateOf(false) }
    var charge by remember { mutableStateOf(true) }
    AlertDialog(onDismissRequest=onDismiss,title={Text("Назначить услугу")},
        text={Column(verticalArrangement=Arrangement.spacedBy(8.dp)){
            if(addons.isEmpty())Text("Нет активных дополнительных услуг.")
            Box {
                OutlinedButton(onClick = { expanded = true }, enabled = addons.isNotEmpty()) {
                    Text(addons.firstOrNull { it.id == selected }?.name ?: "Выберите услугу")
                }
                DropdownMenu(expanded = expanded, onDismissRequest = { expanded = false }) {
                    addons.forEach { addon ->
                        DropdownMenuItem(
                            text = { Text(addon.name) },
                            onClick = {
                                selected = addon.id
                                expanded = false
                            }
                        )
                    }
                }
            }
            Row(verticalAlignment=Alignment.CenterVertically){Checkbox(charge,{charge=it});Text("Списать стоимость с баланса")}
        }},
        confirmButton={Button(onClick={onAssign(selected,charge)},enabled=addons.isNotEmpty()){Text("Назначить")}},
        dismissButton={TextButton(onClick=onDismiss){Text("Отмена")}}
    )
}

@Composable
private fun PlanEditorDialog(plan:AdminConsolePlan?,onDismiss:()->Unit,onSave:(AdminConsolePlan)->Unit) {
    var id by remember(plan?.id) { mutableStateOf(plan?.id.orEmpty()) }
    var name by remember(plan?.id) { mutableStateOf(plan?.name.orEmpty()) }
    var price by remember(plan?.id) { mutableStateOf(plan?.monthlyPriceKopecks?.let(::formatRub).orEmpty()) }
    var quota by remember(plan?.id) { mutableStateOf(plan?.trafficQuotaBytes?.let{(it/1_000_000_000L).toString()}.orEmpty()) }
    var speed by remember(plan?.id) { mutableStateOf(plan?.maxClientMbps?.toString().orEmpty()) }
    var active by remember(plan?.id) { mutableStateOf(plan?.isActive ?: true) }
    AlertDialog(onDismissRequest=onDismiss,title={Text(if(plan==null)"Создать тариф" else "Редактировать тариф")},
        text={Column(verticalArrangement=Arrangement.spacedBy(8.dp)){
            OutlinedTextField(id,{id=it},label={Text("ID тарифа")},enabled=plan==null,singleLine=true)
            OutlinedTextField(name,{name=it},label={Text("Название")},singleLine=true)
            OutlinedTextField(price,{price=it},label={Text("Цена в рублях за месяц")},singleLine=true)
            OutlinedTextField(quota,{quota=it},label={Text("Квота GB (пусто — без лимита)")},singleLine=true)
            OutlinedTextField(speed,{speed=it},label={Text("Скорость Мбит/с (0,1–1000; пусто — по умолчанию)")},singleLine=true)
            Row(verticalAlignment=Alignment.CenterVertically){Checkbox(active,{active=it});Text("Активен")}
        }},
        confirmButton={Button(onClick={
            val p=parseKopecks(price);val q=quota.takeIf{it.isNotBlank()}?.toLongOrNull();val sp=speed.takeIf{it.isNotBlank()}?.replace(',', '.')?.toDoubleOrNull()
            if(id.isNotBlank()&&name.isNotBlank()&&p!=null&&p>=0&&(quota.isBlank()||q!=null&&q>=0)&&(speed.isBlank()||sp!=null&&sp>=0.1&&sp<=1000.0))
                onSave(AdminConsolePlan(id.trim(),name.trim(),p,q?.times(1_000_000_000L),sp,active,plan?.includedDevices?:5,plan?.maxDevices?:50,plan?.extraDeviceMonthlyKopecks?:2000))
        },enabled=id.isNotBlank()&&name.isNotBlank()&&parseKopecks(price)!=null&&(quota.isBlank()||quota.toLongOrNull()?.let{it>=0}==true)&&(speed.isBlank()||speed.replace(',', '.').toDoubleOrNull()?.let{it>=0.1}==true)){Text("Сохранить")}},
        dismissButton={TextButton(onClick=onDismiss){Text("Отмена")}}
    )
}

@Composable
private fun AddonEditorDialog(addon:AdminConsoleAddon?,onDismiss:()->Unit,onSave:(AdminConsoleAddon)->Unit) {
    var id by remember(addon?.id) { mutableStateOf(addon?.id.orEmpty()) }
    var name by remember(addon?.id) { mutableStateOf(addon?.name.orEmpty()) }
    var description by remember(addon?.id) { mutableStateOf(addon?.description.orEmpty()) }
    var price by remember(addon?.id) { mutableStateOf(addon?.priceKopecks?.let(::formatRub).orEmpty()) }
    var days by remember(addon?.id) { mutableStateOf(addon?.billingPeriodDays?.toString() ?: "30") }
    var config by remember(addon?.id) { mutableStateOf(addon?.config ?: "{}") }
    var active by remember(addon?.id) { mutableStateOf(addon?.isActive ?: true) }
    AlertDialog(onDismissRequest=onDismiss,title={Text(if(addon==null)"Новая услуга" else "Редактировать услугу")},
        text={Column(verticalArrangement=Arrangement.spacedBy(8.dp)){
            OutlinedTextField(id,{id=it},label={Text("ID услуги")},enabled=addon==null,singleLine=true)
            OutlinedTextField(name,{name=it},label={Text("Название")},singleLine=true)
            OutlinedTextField(description,{description=it},label={Text("Описание")})
            OutlinedTextField(price,{price=it},label={Text("Цена, руб.")},singleLine=true)
            OutlinedTextField(days,{days=it},label={Text("Период, дней")},singleLine=true)
            OutlinedTextField(config,{config=it},label={Text("Конфигурация JSON")},minLines=2)
            Row(verticalAlignment=Alignment.CenterVertically){Checkbox(active,{active=it});Text("Активна")}
        }},
        confirmButton={Button(onClick={
            val p=parseKopecks(price);val period=days.toIntOrNull()
            if(id.isNotBlank()&&name.isNotBlank()&&p!=null&&p>=0&&period != null && period in 1..3650&&runCatching{org.json.JSONObject(config)}.isSuccess)
                onSave(AdminConsoleAddon(id.trim(),name.trim(),description,p,period,config,active))
        },enabled=id.isNotBlank()&&name.isNotBlank()&&parseKopecks(price)!=null&&days.toIntOrNull()?.let { it in 1..3650 } == true){Text("Сохранить")}},
        dismissButton={TextButton(onClick=onDismiss){Text("Отмена")}}
    )
}

@Composable
private fun LinearProgressIndicatorCompat() {
    androidx.compose.material3.LinearProgressIndicator(modifier=Modifier.fillMaxWidth())
}

private fun parseKopecks(value:String):Long? = runCatching {
    BigDecimal(value.trim().replace(',','.')).movePointRight(2).longValueExact()
}.getOrNull()

private fun formatRub(kopecks:Long):String = BigDecimal.valueOf(kopecks,2).stripTrailingZeros().toPlainString()

private fun formatBytes(bytes:Long):String = when {
    bytes>=1_000_000_000L -> "${BigDecimal(bytes).divide(BigDecimal(1_000_000_000L),2,java.math.RoundingMode.HALF_UP).stripTrailingZeros().toPlainString()} GB"
    bytes>=1_000_000L -> "${bytes/1_000_000} MB"
    else -> "$bytes B"
}
