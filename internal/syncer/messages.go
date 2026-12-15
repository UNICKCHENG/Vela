package syncer

import "vela/internal/l10n"

// What a folder reports while and after it runs.
var (
	checking        = l10n.New("checkingDirs", "checking folders")
	transferring    = l10n.New("transferring", "transferring and verifying")
	verified        = l10n.New("verified", "verified")
	verifiedChanges = l10n.New("verifiedChanges", "verified changes")
	paused          = l10n.New("paused", "paused")
	interrupted     = l10n.New("interrupted", "the last sync did not finish; check again")
	keyNotSaved     = l10n.New("keyFailed", "synced, but the password could not be saved to the keychain")
	saveFailed      = l10n.New("saveHistory", "could not save the sync record; check the disk")
)

// Errors that stop a run or a request.
var (
	review         = l10n.New("needReview", "changes need review")
	busy           = l10n.New("busy", "the folder is syncing or missing")
	invalidMinutes = l10n.New("invalidMinutes", "enter a whole number of minutes above 0")
	errPrivateRoot = l10n.New("protectedConfig", "the folder holds Vela or rclone configuration")

	errPrivateState = l10n.New("privateState", "the task folder must be private to the current user")
	errRunning      = l10n.New("alreadyRunning", "Vela is already running")
	errCorrupt      = l10n.New("corruptState", "sync records are damaged; stopped")
	errSavedOverlap = l10n.New("savedOverlap", "saved sync folders overlap")
	errWriteState   = l10n.New("writeHistory", "could not write the sync record")
	errSaveTask     = l10n.New("saveTask", "could not save the folder")
	errWaitStop     = l10n.New("waitStop", "wait for the sync to stop")
	errRemove       = l10n.New("removeFailed", "could not remove the folder")
	errCreateTest   = l10n.New("createTest", "could not create the local test folder")

	errOptions      = l10n.New("invalidOptions", "invalid sync options")
	errChooseChild  = l10n.New("chooseChild", "choose a separate subfolder without line breaks or relative steps")
	errExcludes     = l10n.New("badExcludes", "invalid exclude rules")
	errTestFolder   = l10n.New("testFolder", "local testing can only use Local or Restore in the test folder")
	errOverlap      = l10n.New("overlap", "the folder overlaps another sync")
	errDirection    = l10n.New("invalidDirection", "invalid sync direction")
	errChangeCrypt  = l10n.New("changeEncryption", "choose a new empty cloud folder to change encryption")
	errAlreadyCrypt = l10n.New("alreadyCrypt", "the connection already uses rclone crypt")
	errBucket       = l10n.New("bucket", "choose a folder inside the bucket")
	errBadDir       = l10n.New("badDir", "invalid folder")
	errSubfolder    = l10n.New("subfolder", "choose a subfolder")

	errMissingLocal     = l10n.New("missingLocal", "the local folder is missing or holds a symbolic link")
	errLocalUnavailable = l10n.New("localUnavailable", "the local folder is unavailable")
	errReplaced         = l10n.New("replaced", "the local folder was replaced or cannot be accessed")
	errNeedEmptyLocal   = l10n.New("needEmptyLocal", "choose an empty local folder for the first two-way link")
	errHistoryDir       = l10n.New("historyDir", "could not create the local history folder")
	errHistoryAccess    = l10n.New("historyPermissions", "the history folder is not private")

	errReadMarker    = l10n.New("readRecovery", "could not read the cloud recovery details")
	errBadMarker     = l10n.New("badCloudID", "the cloud folder ID is invalid")
	errManagedParent = l10n.New("managedParent", "a parent folder is synced by Vela; choose it instead")
	errCloudChanged  = l10n.New("cloudChanged", "the cloud folder ID changed; stopped")
	errCryptMismatch = l10n.New("cryptMismatch", "the cloud encryption settings do not match")
	errNotEmpty      = l10n.New("notEmpty", "a folder with files cannot turn on encryption")
	errNoRecovery    = l10n.New("noRecovery", "no recovery details for an encrypted folder")
	errPassword      = l10n.New("validPassword", "enter a valid encryption password")
	errBucketHistory = l10n.New("chooseBucketFolder", "choose a folder inside the bucket to keep encrypted history there")
	errUnlockFirst   = l10n.New("unlockFirst", "unlock the encrypted folder first")

	errFirstEmpty    = l10n.New("firstEmpty", "the first two-way sync needs one empty side")
	errEmptySource   = l10n.New("emptySource", "the source folder is empty; stopped to protect the destination")
	errEncryptEmpty  = l10n.New("encryptEmpty", "a new encrypted folder needs at least one local file")
	errNoCloudFiles  = l10n.New("noCloudFiles", "no files in the cloud folder")
	errMobileReplace = l10n.New("mobileConflict", "mobile does not replace files")
	errLostID        = l10n.New("lostID", "the folder ID is missing; stopped")
	errSaveID        = l10n.New("saveID", "could not save the folder ID")
	errChanged       = l10n.New("changed", "the folder changed during the transfer; check again")

	ErrExportLocked = l10n.New("exportLocked", "unlock every encrypted folder and finish its first sync")
	ErrExportPath   = l10n.New("exportPath", "choose a new file name outside the sync folders")
	ErrExportWrite  = l10n.New("exportWrite", "could not export the configuration")
)
