package dev.mygo

import android.app.Activity
import android.content.Intent
import android.net.Uri
import android.provider.DocumentsContract as Docs
import android.provider.DocumentsContract.Document as Doc
import org.json.JSONArray
import org.json.JSONObject
import java.util.concurrent.Executors

class VelaTree : MyGoPlugin {
    private val io = Executors.newSingleThreadExecutor()
    private val resolver get() = PluginHost.context.contentResolver
    private val rw = Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_GRANT_WRITE_URI_PERMISSION

    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        if (method == "choose") {
            val intent = Intent(Intent.ACTION_OPEN_DOCUMENT_TREE).addFlags(
                rw or Intent.FLAG_GRANT_PERSISTABLE_URI_PERMISSION or Intent.FLAG_GRANT_PREFIX_URI_PERMISSION)
            PluginHost.startForResult(intent) { code, result ->
                val tree = result?.data
                if (code != Activity.RESULT_OK || tree == null) reply.success(null)
                else io.execute {
                    try {
                        resolver.takePersistableUriPermission(tree, rw)
                        val root = Docs.buildDocumentUriUsingTree(tree, Docs.getTreeDocumentId(tree))
                        reply.success(JSONObject().put("uri", tree.toString()).put("name", rows(root).single().getString("name")))
                    } catch (_: Exception) { reply.failure(PluginFailure("access")) }
                }
            }
            return
        }
        io.execute {
            try {
                val tree = Uri.parse(args.getString("uri"))
                check(resolver.persistedUriPermissions.any { it.uri == tree && it.isReadPermission && it.isWritePermission })
                val id = Docs.getTreeDocumentId(tree)
                val root = Docs.buildDocumentUriUsingTree(tree, id)
                val parts = args.getString("path").split('/').filter { it.isNotEmpty() }
                require(parts.none { it == "." || it == ".." })
                val result = when (method) {
                    "identity" -> rows(root).single().getString("id")
                    "list" -> JSONArray(children(resolve(root, parts, false) ?: error("folder")))
                    "stat" -> resolve(root, parts, false)?.let { rows(it).single() } ?: JSONObject()
                    "open" -> resolver.openFileDescriptor(resolve(root, parts, false) ?: error("file"), "r")!!.detachFd()
                    "create" -> {
                        val dir = resolve(root, parts.dropLast(1), true) ?: error("folder")
                        val name = parts.last()
                        check(children(dir).none { it.getString("name") == name })
                        val created = Docs.createDocument(resolver, dir, "application/octet-stream", name) ?: error("create")
                        check(rows(created).single().getString("name") == name)
                        resolver.openFileDescriptor(created, "w")!!.detachFd()
                    }
                    else -> error("method")
                }
                reply.success(result)
            } catch (_: Exception) { reply.failure(PluginFailure("access")) }
        }
    }

    private fun resolve(root: Uri, parts: List<String>, createDirs: Boolean): Uri? {
        var current = root
        for (part in parts) {
            val matches = children(current).filter { it.getString("name") == part }
            current = when {
                matches.size == 1 -> Docs.buildDocumentUriUsingTree(root, matches.single().getString("id"))
                matches.isNotEmpty() -> error("ambiguous")
                createDirs -> Docs.createDocument(resolver, current, Doc.MIME_TYPE_DIR, part) ?: error("mkdir")
                else -> return null
            }
        }
        return current
    }

    private fun children(dir: Uri) = rows(Docs.buildChildDocumentsUriUsingTree(dir, Docs.getDocumentId(dir)))

    private fun rows(uri: Uri): List<JSONObject> {
        val cols = arrayOf(Doc.COLUMN_DOCUMENT_ID, Doc.COLUMN_DISPLAY_NAME, Doc.COLUMN_MIME_TYPE,
            Doc.COLUMN_SIZE, Doc.COLUMN_LAST_MODIFIED)
        val cursor = resolver.query(uri, cols, null, null, null) ?: error("query")
        return cursor.use { c ->
            check(!c.extras.getBoolean(Docs.EXTRA_LOADING) && !c.extras.containsKey(Docs.EXTRA_ERROR))
            val out = mutableListOf<JSONObject>()
            while (c.moveToNext()) {
                val dir = c.getString(2) == Doc.MIME_TYPE_DIR
                check(dir || !c.isNull(3))
                out.add(JSONObject().put("id", c.getString(0)).put("name", c.getString(1))
                    .put("directory", dir).put("size", c.getLong(3)).put("modified", c.getLong(4)))
            }
            out
        }
    }
}
