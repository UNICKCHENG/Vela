package syncer

import (
	"fmt"

	"vela/internal/engine"
	"vela/internal/l10n"
)

// Schedules that tasks saved before 2026-12 hold as Chinese labels.
var legacySchedules = map[string]string{"自动": Auto, "每 15 分钟": "15m", "每小时": "60m", "手动": Manual, "仅执行一次": Once}

// Messages that tasks saved before 2026-12 hold as text: each text the
// engine and syncer ever returned, taken from the history of their Go
// sources. Texts for conditions that no longer stop a sync read as the
// nearest current message.
var legacyMessages = map[string]l10n.Message{
	"请先解锁所有加密文件夹并完成首次同步。":              ErrExportLocked,
	"请在同步文件夹外选择新的文件名。":                 ErrExportPath,
	"无法导出配置，请检查权限和可用空间。":               ErrExportWrite,
	"任务正在执行或不存在":                       busy,
	"正在检查目录":                           checking,
	"本地文件已变化，请重新检查":                    engine.ErrChanged,
	"请同时填写 Client ID 和 Client Secret。": engine.ErrClient,
	"无法读取连接，请检查配置文件。":                  engine.ErrConfig,
	"密码错误或云端校验文件损坏":                    engine.ErrDecrypt,
	"已有同名连接，请使用其他名称。":                  engine.ErrDuplicate,
	"请填写有效的 HTTPS 服务地址。":               engine.ErrEndpoint,
	"rclone 操作失败，请检查连接、访问权限和可用空间":      engine.ErrIO,
	"无法解锁，请检查密码。":                      engine.ErrLocked,
	"授权未完成，请重试或导入已有连接。":                engine.ErrLogin,
	"云端目录不存在":                          engine.ErrMissing,
	"请填写连接名称、区域和访问密钥。":                 engine.ErrS3,
	"新密码至少需要 12 个字符":                   engine.ErrShortPassword,
	"存在不兼容的文件路径，已停止":                   engine.ErrUnsafe,
	"存在仅大小写不同的路径，已停止":                  engine.ErrUnsafe,
	"文件与目录重名，已停止":                      engine.ErrUnsafe,
	"本地存在符号链接、特殊文件或不可访问目录，请检查后重试":      engine.ErrUnsafe,
	"目录有重名或不支持的文件，无法安全同步":              engine.ErrUnsafe,
	"请先配置支持的 rclone 云存储":               engine.ErrUnsupported,
	"内容校验未通过，已保留上次同步记录":                engine.ErrVerify,
	"此连接已启用 rclone crypt，无需再次加密。":      errAlreadyCrypt,
	"目录无效":        errBadDir,
	"云端标识异常":      errBadMarker,
	"请选择存储桶内的子目录": errBucket,
	"请选择存储桶内的子目录，以便在同一存储桶保存加密历史":   errBucketHistory,
	"如需更改加密方式，请选择新的空云端文件夹。原文件会保留。": errChangeCrypt,
	"传输期间目录有变动，未更新基线，请重新检查":        errChanged,
	"请选择独立的子目录，路径不能包含冒号、换行或相对跳转":   errChooseChild,
	"请选择独立的子目录，路径不能包含换行或相对跳转":      errChooseChild,
	"云端目录标识已变化，已停止":                errCloudChanged,
	"同步记录损坏，已停止启动":                 errCorrupt,
	"无法创建本机测试目录":                   errCreateTest,
	"云端加密设置不匹配，请重新选择目录":            errCryptMismatch,
	"无效的同步方向":                      errDirection,
	"源目录为空，已停止以保护目标文件":             errEmptySource,
	"加密新目录需要至少一个本地文件":              errEncryptEmpty,
	"排除规则无效": errExcludes,
	"首次双向同步需要一端为空，请选择空目录以避免覆盖": errFirstEmpty,
	"历史目录权限不安全":                      errHistoryAccess,
	"无法建立本地历史目录":                     errHistoryDir,
	"本地目录不可用":                        errLocalUnavailable,
	"目录标识丢失，已停止":                     errLostID,
	"上层目录已由 Vela 管理，请直接选择上层目录":       errManagedParent,
	"本地目录不存在或包含符号链接":                 errMissingLocal,
	"移动端暂不覆盖文件，请先处理同名文件。":            errMobileReplace,
	"首次关联双向同步时，请选择本地空文件夹。":           errNeedEmptyLocal,
	"未找到云端文件，请选择已有数据的文件夹。":           errNoCloudFiles,
	"未找到加密目录恢复信息":                    errNoRecovery,
	"已有文件的目录不能直接启用加密":                errNotEmpty,
	"同步选项无效":                         errOptions,
	"目录与已有任务重叠":                      errOverlap,
	"请输入有效的加密密码":                     errPassword,
	"该目录包含 Vela 或 rclone 配置，不能同步":    errPrivateRoot,
	"任务目录必须为当前用户私有":                  errPrivateState,
	"无法读取云端恢复信息":                     errReadMarker,
	"无法移除任务":                         errRemove,
	"本地目录已替换或无法访问":                   errReplaced,
	"Vela 已在运行":                      errRunning,
	"无法保存目录标识":                       errSaveID,
	"无法保存任务":                         errSaveTask,
	"已保存的同步目录重叠":                     errSavedOverlap,
	"请选择子目录":                         errSubfolder,
	"本机测试只能选择测试目录中的 Local 或 Restore": errTestFolder,
	"请先解锁加密目录":                       errUnlockFirst,
	"请等待任务停止":                        errWaitStop,
	"无法写入同步记录":                       errWriteState,
	"上次任务未完成，请重新检查":                  interrupted,
	"请输入大于 0 的整数分钟数。":                invalidMinutes,
	"同步已完成，但未能将密码保存到钥匙串。":            keyNotSaved,
	"permission denied":              l10n.Denied,
	"context deadline exceeded":      l10n.Timeout,
	"已暂停":                            paused,
	"需要核对变更":                         review,
	"同步记录保存失败，请检查磁盘":                 saveFailed,
	"正在传输并校验":                        transferring,
	"正在校验内容":                         transferring,
	"校验完成":                           verified,
}

// legacyVerified is the history text of a successful run with its count.
const legacyVerified = "已校验 %d 项变更"

// upgrade rewrites what a task saved before 2026-12 holds as Chinese
// text. It leaves a current task as it is, so loading twice gives the
// same task.
func (t *Task) upgrade() {
	if code, ok := legacySchedules[t.Frequency]; ok {
		t.Frequency = code
	}
	t.Message = upgradeMessage(t.Message)
	for i := range t.History {
		t.History[i].Message = upgradeMessage(t.History[i].Message)
	}
}

// upgradeMessage returns the message that saved text meant. Text it
// cannot place, such as an error rclone or the OS once returned, reads
// as the general rclone error.
func upgradeMessage(m l10n.Message) l10n.Message {
	if m.Key == "" || m.Known() {
		return m
	}
	if known, ok := legacyMessages[m.Key]; ok {
		return known
	}
	var n int
	if _, err := fmt.Sscanf(m.Key, legacyVerified, &n); err == nil && fmt.Sprintf(legacyVerified, n) == m.Key {
		return verifiedChanges.Count(n)
	}
	return l10n.Failed
}
