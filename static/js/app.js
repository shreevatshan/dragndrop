document.addEventListener('DOMContentLoaded', function() {
    // Tab switching functionality
    const tabBtns = document.querySelectorAll('.tab-btn');
    const tabPanes = document.querySelectorAll('.tab-pane');
    
    tabBtns.forEach(btn => {
        btn.addEventListener('click', function() {
            // Remove active class from all buttons and panes
            tabBtns.forEach(b => b.classList.remove('active'));
            tabPanes.forEach(p => p.classList.remove('active'));
            
            // Add active class to clicked button and corresponding pane
            this.classList.add('active');
            const tabId = this.getAttribute('data-tab');
            document.getElementById(tabId).classList.add('active');
            
            // If download tab is selected, load the file list
            if (tabId === 'download') {
                loadFileList();
            }
        });
    });
    
    // File upload functionality
    const dropArea = document.getElementById('drop-area');
    const fileInput = document.getElementById('fileInput');
    const folderInput = document.getElementById('folderInput');
    const uploadList = document.getElementById('uploadList');
    const uploadProgress = document.getElementById('uploadProgress');
    const progressFill = document.getElementById('progressFill');
    const progressText = document.getElementById('progressText');
    
    // Prevent default drag behaviors
    ['dragenter', 'dragover', 'dragleave', 'drop'].forEach(eventName => {
        dropArea.addEventListener(eventName, preventDefaults, false);
    });
    
    function preventDefaults(e) {
        e.preventDefault();
        e.stopPropagation();
    }
    
    // Highlight drop area when item is dragged over it
    ['dragenter', 'dragover'].forEach(eventName => {
        dropArea.addEventListener(eventName, highlight, false);
    });
    
    ['dragleave', 'drop'].forEach(eventName => {
        dropArea.addEventListener(eventName, unhighlight, false);
    });
    
    function highlight() {
        dropArea.classList.add('highlight');
    }
    
    function unhighlight() {
        dropArea.classList.remove('highlight');
    }
    
    // Handle dropped files
    dropArea.addEventListener('drop', handleDrop, false);
    
    function handleDrop(e) {
        const dt = e.dataTransfer;
        const files = dt.files;
        
        // Check if this is a folder drop by looking at the items
        let isFolder = false;
        
        // If dataTransfer.items is available, we can check if any item is a directory
        if (dt.items && dt.items.length > 0) {
            for (let i = 0; i < dt.items.length; i++) {
                // Try to get the entry (Chrome and Firefox support this)
                const entry = dt.items[i].webkitGetAsEntry && dt.items[i].webkitGetAsEntry();
                if (entry && entry.isDirectory) {
                    isFolder = true;
                    break;
                }
            }
        }
        
        // If we couldn't determine if it's a folder, check if any file has a path separator
        if (!isFolder && files.length > 0) {
            for (let i = 0; i < files.length; i++) {
                if (files[i].name.includes('/') || files[i].name.includes('\\')) {
                    isFolder = true;
                    break;
                }
            }
        }
        
        // If it's a folder, show a warning message
        if (isFolder) {
            showToast('Please use the "Choose Folder" button for folder uploads', true);
            return;
        }
        
        // Only handle files, not folders
        handleFiles(files, false);
    }
    
    // Handle selected files from file input
    fileInput.addEventListener('change', function() {
        handleFiles(this.files, false);
    });
    
    // Handle selected folders from folder input
    folderInput.addEventListener('change', function() {
        handleFiles(this.files, true);
    });

    // Grey out the duration field when auto-delete is turned off.
    const autoDeleteToggle = document.getElementById('autoDelete');
    const ttlInputField = document.getElementById('ttlInput');
    if (autoDeleteToggle && ttlInputField) {
        const syncTtlField = () => { ttlInputField.disabled = !autoDeleteToggle.checked; };
        autoDeleteToggle.addEventListener('change', syncTtlField);
        syncTtlField();
    }
    
    // Initialize toggle button for upload list
    const toggleUploadListBtn = document.getElementById('toggleUploadList');
    toggleUploadListBtn.addEventListener('click', function() {
        const uploadList = document.getElementById('uploadList');
        uploadList.classList.toggle('collapsed');
        this.classList.toggle('collapsed');
        this.textContent = uploadList.classList.contains('collapsed') ? '►' : '▼';
    });
    
    // File counter elements
    const pendingCountEl = document.getElementById('pendingCount');
    const successCountEl = document.getElementById('successCount');
    const failedCountEl = document.getElementById('failedCount');
    
    // File counters
    let fileCounters = {
        pending: 0,
        success: 0,
        failed: 0
    };
    
    // Update file counters
    function updateFileCounters() {
        pendingCountEl.textContent = fileCounters.pending;
        successCountEl.textContent = fileCounters.success;
        failedCountEl.textContent = fileCounters.failed;
    }
    
    function handleFiles(files, isFolder) {
        // Clear the upload list and reset counters
        uploadList.innerHTML = '';
        
        // Log the total number of files
        console.log(`Total files to upload: ${files.length}`);
        
        fileCounters = {
            pending: files.length,
            success: 0,
            failed: 0
        };
        updateFileCounters();
        
        // Display each file in the upload list with pending status
        Array.from(files).forEach(file => {
            const li = document.createElement('li');
            li.id = `file-${file.name.replace(/[^a-zA-Z0-9]/g, '-')}`;
            
            const fileInfo = document.createElement('div');
            const path = isFolder ? file.webkitRelativePath : file.name;
            fileInfo.textContent = `${path} (${formatFileSize(file.size)})`;
            
            const fileStatus = document.createElement('span');
            fileStatus.className = 'file-status pending';
            fileStatus.textContent = 'Pending';
            
            li.appendChild(fileInfo);
            li.appendChild(fileStatus);
            uploadList.appendChild(li);
        });
        
        // Upload the files
        uploadFiles(files, isFolder);
    }
    
    function formatFileSize(bytes) {
        if (bytes === 0) return '0 Bytes';
        
        const k = 1024;
        const sizes = ['Bytes', 'KB', 'MB', 'GB', 'TB'];
        const i = Math.floor(Math.log(bytes) / Math.log(k));
        
        return parseFloat((bytes / Math.pow(k, i)).toFixed(2)) + ' ' + sizes[i];
    }
    
    function uploadFiles(files, isFolder) {
        // Show progress bar
        uploadProgress.style.display = 'block';
        progressFill.style.width = '0%';
        progressText.textContent = 'Preparing upload...';
        
        // Create FormData object
        const formData = new FormData();
        
        // Upload one file at a time for simplicity
        // In a real app, you might want to handle multiple files
        if (files.length > 0) {
            const file = files[0];
            formData.append('file', file);
            
            // If it's a folder upload, add the path information
            if (isFolder) {
                // If webkitRelativePath is available, use it
                if (file.webkitRelativePath) {
                    formData.append('path', file.webkitRelativePath);
                } else {
                    // For drag and drop folders, we need to create a path
                    // Use the file name as the path since it's likely to contain folder structure
                    // for drag and dropped folders
                    formData.append('path', file.name);
                    console.log('Using file name as path for drag and drop folder:', file.name);
                }
            }
            
            // Update file status to uploading
            const fileId = `file-${file.name.replace(/[^a-zA-Z0-9]/g, '-')}`;
            const fileItem = document.getElementById(fileId);
            if (fileItem) {
                const statusElement = fileItem.querySelector('.file-status');
                if (statusElement) {
                    statusElement.className = 'file-status uploading';
                    statusElement.textContent = 'Uploading...';
                }
            }
            
            // Update counters
            fileCounters.pending--;
            updateFileCounters();
            
            // Send the file to the server
            const xhr = new XMLHttpRequest();
            
            xhr.upload.addEventListener('progress', function(e) {
                if (e.lengthComputable) {
                    const percentComplete = (e.loaded / e.total) * 100;
                    const loadedSize = formatFileSize(e.loaded);
                    const totalSize = formatFileSize(e.total);
                    
                    progressFill.style.width = percentComplete + '%';
                    progressText.textContent = `Uploading: ${loadedSize} of ${totalSize} (${Math.round(percentComplete)}%)`;
                    
                    // Update file status with progress
                    if (fileItem) {
                        const statusElement = fileItem.querySelector('.file-status');
                        if (statusElement) {
                            statusElement.textContent = `${Math.round(percentComplete)}%`;
                        }
                    }
                }
            });
            
            xhr.addEventListener('load', function() {
                if (xhr.status === 200) {
                    const response = JSON.parse(xhr.responseText);
                    progressText.textContent = 'Upload complete!';
                    
                    // Update file status to success
                    if (fileItem) {
                        const statusElement = fileItem.querySelector('.file-status');
                        if (statusElement) {
                            statusElement.className = 'file-status success';
                            statusElement.textContent = 'Success';
                        }
                    }
                    
                    // Update counters
                    fileCounters.success++;
                    updateFileCounters();
                    
                    // Log success
                    console.log(`Successfully uploaded file: ${file.name}`);
                    console.log(`Progress: ${fileCounters.success + fileCounters.failed}/${files.length} files processed`);
                    
                    // If there are more files, upload the next one
                    if (files.length > 1) {
                        // Use setTimeout to give the browser a chance to update the UI
                        setTimeout(() => {
                            uploadFiles(Array.from(files).slice(1), isFolder);
                        }, 10);
                    } else {
                        // All files have been processed, hide progress bar after a delay
                        setTimeout(() => {
                            uploadProgress.style.display = 'none';
                            progressText.textContent = '';
                            progressFill.style.width = '0%';
                            
                            // Final check to ensure all files have been updated in the UI
                            const pendingItems = document.querySelectorAll('.file-status.pending');
                            pendingItems.forEach(item => {
                                item.className = 'file-status success';
                                item.textContent = 'Success';
                            });
                            
                            // Update counters one last time
                            fileCounters.success += fileCounters.pending;
                            fileCounters.pending = 0;
                            updateFileCounters();
                            
                            console.log('Upload complete. Final counts:', fileCounters);
                        }, 2000);
                    }
                } else {
                    // Try to parse error message from response
                    let errorMessage;
                    try {
                        const errorResponse = JSON.parse(xhr.responseText);
                        errorMessage = errorResponse.error || xhr.statusText;
                    } catch (e) {
                        // If we can't parse the response, just show the status
                        errorMessage = xhr.statusText || 'Error ' + xhr.status;
                    }
                    
                    progressText.textContent = `Upload failed: ${errorMessage}`;
                    progressText.style.color = 'red';
                    
                    // Update file status to error
                    if (fileItem) {
                        const statusElement = fileItem.querySelector('.file-status');
                        if (statusElement) {
                            statusElement.className = 'file-status error';
                            statusElement.textContent = 'Failed';
                            statusElement.title = errorMessage;
                        }
                    }
                    
                    // Update counters
                    fileCounters.failed++;
                    updateFileCounters();
                    
                    // Log failure
                    console.log(`Failed to upload file: ${file.name}, Error: ${errorMessage}`);
                    console.log(`Progress: ${fileCounters.success + fileCounters.failed}/${files.length} files processed`);
                    
                    // Reset progress bar after a delay
                    setTimeout(() => {
                        progressText.style.color = '';
                        uploadProgress.style.display = 'none';
                    }, 5000);
                }
            });
            
            xhr.addEventListener('error', function(e) {
                progressText.textContent = `Upload failed: Network error`;
                progressText.style.color = 'red';
                
                // Update file status to error
                if (fileItem) {
                    const statusElement = fileItem.querySelector('.file-status');
                    if (statusElement) {
                        statusElement.className = 'file-status error';
                        statusElement.textContent = 'Failed';
                        statusElement.title = 'Network error';
                    }
                }
                
                // Update counters
                fileCounters.failed++;
                updateFileCounters();
                
                // Log network error
                console.log(`Network error while uploading file: ${file.name}`);
                console.log(`Progress: ${fileCounters.success + fileCounters.failed}/${files.length} files processed`);
                
                // Reset progress bar after a delay
                setTimeout(() => {
                    progressText.style.color = '';
                    uploadProgress.style.display = 'none';
                }, 5000);
            });
            
            // Attach the chosen time-to-live. Auto-delete off sends the literal
            // "never"; otherwise the duration text (falling back to 30d if blank).
            const autoDelete = document.getElementById('autoDelete');
            const ttlInput = document.getElementById('ttlInput');
            const ttl = (autoDelete && !autoDelete.checked)
                ? 'never'
                : ((ttlInput && ttlInput.value.trim()) || '30d');
            formData.append('ttl', ttl);

            // Same-origin request — use the path prefix only
            const basePath = window.basePath || '';
            xhr.open('POST', basePath + '/upload');
            xhr.send(formData);
        }
    }
    
    // Function to delete a file or folder
    function deleteFile(path) {
        // Same-origin request — use the path prefix only
        const basePath = window.basePath || '';
        const url = basePath + '/delete/' + path;
        
        fetch(url, {
            method: 'DELETE'
        })
        .then(response => {
            if (!response.ok) {
                throw new Error('Failed to delete file');
            }
            return response.json();
        })
        .then(data => {
            // Show success toast
            showToast('File deleted successfully');
            
            // Reload the file list
            loadFileList();
        })
        .catch(error => {
            console.error('Error deleting file:', error);
            showToast('Failed to delete file', true);
        });
    }
    
    // File list functionality
    function loadFileList() {
        const fileList = document.getElementById('fileList');
        fileList.innerHTML = '<p class="loading-text">Reading manifest…</p>';
        
        // Same-origin request — use the path prefix only
        const basePath = window.basePath || '';
        fetch(basePath + '/files')
            .then(response => response.json())
            .then(files => {
                if (files.length === 0) {
                    fileList.innerHTML = '<p class="loading-text">Nothing in storage yet — drop a file to get started.</p>';
                    return;
                }
                
                fileList.innerHTML = '';
                
                // Group files by top-level directory
                const filesByTopDir = {};
                const rootFiles = [];
                
                files.forEach(file => {
                    if (file.path && file.path.includes('/')) {
                        // This is a file in a directory
                        // Get the top-level directory name
                        const topDirName = file.path.split('/')[0];
                        
                        if (!filesByTopDir[topDirName]) {
                            filesByTopDir[topDirName] = [];
                        }
                        filesByTopDir[topDirName].push(file);
                    } else {
                        // This is a root file
                        rootFiles.push(file);
                    }
                });
                
                // First add directories
                Object.keys(filesByTopDir).forEach(dirName => {
                    const dirFiles = filesByTopDir[dirName];
                    
                    const fileItem = document.createElement('div');
                    fileItem.className = 'file-item';
                    
                    const fileInfo = document.createElement('div');
                    fileInfo.className = 'file-info';
                    
                    const fileName = document.createElement('div');
                    fileName.className = 'file-name';
                    fileName.textContent = dirName + ' (folder)';
                    
                    const fileMeta = document.createElement('div');
                    fileMeta.className = 'file-meta';
                    fileMeta.textContent = `${dirFiles.length} files`;
                    
                    fileInfo.appendChild(fileName);
                    fileInfo.appendChild(fileMeta);
                    
                    const fileActions = document.createElement('div');
                    fileActions.className = 'file-actions';
                    
                    // Download as zip button
                    const downloadZipBtn = document.createElement('a');
                    downloadZipBtn.className = 'btn btn-download';
                    downloadZipBtn.textContent = 'Download';
                    // Same-origin download — use the path prefix only
                    const basePath = window.basePath || '';
                    const zipUrl = '/download-zip/' + dirName;
                    downloadZipBtn.href = basePath + zipUrl;
                    downloadZipBtn.setAttribute('download', '');
                    
                    // Copy URL button for folder
                    const copyBtn = document.createElement('button');
                    copyBtn.className = 'btn btn-copy';
                    copyBtn.textContent = 'Copy link';
                    copyBtn.addEventListener('click', function() {
                        // Shareable link — built from the configured public
                        // domain so it resolves from other machines.
                        const basePath = window.basePath || '';
                        const url = publicOrigin() + basePath + zipUrl;
                        
                        // Create a temporary input element
                        const tempInput = document.createElement('input');
                        tempInput.value = url;
                        document.body.appendChild(tempInput);
                        
                        // Select the text and copy it
                        tempInput.select();
                        document.execCommand('copy');
                        
                        // Remove the temporary element
                        document.body.removeChild(tempInput);
                        
                        // Show toast notification
                        showToast('Link copied to clipboard!');
                    });
                    
                    // Delete button for folder
                    const deleteBtn = document.createElement('button');
                    deleteBtn.className = 'btn btn-delete';
                    deleteBtn.textContent = 'Delete';
                    deleteBtn.addEventListener('click', function() {
                        if (confirm(`Are you sure you want to delete the folder "${dirName}" and all its contents?`)) {
                            deleteFile(dirName);
                        }
                    });
                    
                    fileActions.appendChild(downloadZipBtn);
                    fileActions.appendChild(copyBtn);
                    fileActions.appendChild(deleteBtn);
                    
                    fileItem.appendChild(fileInfo);
                    fileItem.appendChild(fileActions);
                    
                    fileList.appendChild(fileItem);
                });
                
                // Then add individual files
                rootFiles.forEach(file => {
                    const fileItem = document.createElement('div');
                    fileItem.className = 'file-item';
                    
                    const fileInfo = document.createElement('div');
                    fileInfo.className = 'file-info';
                    
                    const fileName = document.createElement('div');
                    fileName.className = 'file-name';
                    fileName.textContent = file.name;
                    
                    const fileMeta = document.createElement('div');
                    fileMeta.className = 'file-meta';
                    const expiryText = file.expiresAt
                        ? `Expires ${formatDate(file.expiresAt)}`
                        : 'Expires: never';
                    fileMeta.textContent = `${formatFileSize(file.size)} • ${formatDate(file.uploadedAt)} • ${expiryText}`;
                    
                    fileInfo.appendChild(fileName);
                    fileInfo.appendChild(fileMeta);
                    
                    const fileActions = document.createElement('div');
                    fileActions.className = 'file-actions';
                    
                    const downloadBtn = document.createElement('a');
                    downloadBtn.className = 'btn btn-download';
                    downloadBtn.textContent = 'Download';
                    // Same-origin download — use the path prefix only
                    const basePath = window.basePath || '';
                    // Ensure we don't double up on slashes
                    const fileUrl = file.url.startsWith('/') ? file.url : '/' + file.url;
                    downloadBtn.href = basePath + fileUrl;
                    downloadBtn.setAttribute('download', '');
                    
                    const copyBtn = document.createElement('button');
                    copyBtn.className = 'btn btn-copy';
                    copyBtn.textContent = 'Copy link';
                    copyBtn.addEventListener('click', function() {
                        // Shareable link — built from the configured public
                        // domain so it resolves from other machines.
                        const basePath = window.basePath || '';
                        // Ensure we don't double up on slashes
                        const fileUrl = file.url.startsWith('/') ? file.url : '/' + file.url;
                        const url = publicOrigin() + basePath + fileUrl;
                        
                        // Create a temporary input element
                        const tempInput = document.createElement('input');
                        tempInput.value = url;
                        document.body.appendChild(tempInput);
                        
                        // Select the text and copy it
                        tempInput.select();
                        document.execCommand('copy');
                        
                        // Remove the temporary element
                        document.body.removeChild(tempInput);
                        
                        // Show toast notification
                        showToast('Link copied to clipboard!');
                    });
                    
                    // Delete button for file
                    const deleteBtn = document.createElement('button');
                    deleteBtn.className = 'btn btn-delete';
                    deleteBtn.textContent = 'Delete';
                    deleteBtn.addEventListener('click', function() {
                        if (confirm(`Are you sure you want to delete "${file.name}"?`)) {
                            // Extract the path from the URL
                            const path = file.path || file.name;
                            deleteFile(path);
                        }
                    });
                    
                    fileActions.appendChild(downloadBtn);
                    fileActions.appendChild(copyBtn);
                    fileActions.appendChild(deleteBtn);
                    
                    fileItem.appendChild(fileInfo);
                    fileItem.appendChild(fileActions);
                    
                    fileList.appendChild(fileItem);
                });
            })
            .catch(error => {
                console.error('Error loading files:', error);
                fileList.innerHTML = '<p class="loading-text">Error loading files</p>';
            });
    }
    
    function formatDate(dateString) {
        const date = new Date(dateString);
        return date.toLocaleDateString() + ' ' + date.toLocaleTimeString();
    }
    
    // Toast notification
    function showToast(message = 'Link copied to clipboard!', isError = false) {
        const toast = document.getElementById('toast');
        toast.textContent = message;
        toast.classList.toggle('error', isError);
        toast.classList.add('show');
        
        setTimeout(() => {
            toast.classList.remove('show');
        }, 3000);
    }
    
    // Create upload icon SVG
    createUploadIcon();
});

// Build the origin used for shareable "Copy link" URLs from the configured
// public domain. A full origin (e.g. "https://files.example.com") is used
// verbatim; a bare host (e.g. "192.168.1.50") reuses the browser's current
// scheme and port. Falls back to the browser origin if nothing is configured.
function publicOrigin() {
    const domain = (window.publicDomain || '').trim();
    if (!domain) {
        return window.location.origin;
    }
    if (/^https?:\/\//i.test(domain)) {
        // Full origin provided — strip any trailing slash.
        return domain.replace(/\/+$/, '');
    }
    // Bare host (optionally host:port) — keep the browser's scheme, and its
    // port unless the host already carries one.
    const scheme = window.location.protocol; // includes trailing ":"
    const port = domain.includes(':') ? '' : (window.location.port ? ':' + window.location.port : '');
    return scheme + '//' + domain + port;
}

// Fallback function to copy text to clipboard
function fallbackCopyTextToClipboard(text) {
    const textArea = document.createElement("textarea");
    textArea.value = text;
    
    // Make the textarea out of viewport
    textArea.style.position = "fixed";
    textArea.style.left = "-999999px";
    textArea.style.top = "-999999px";
    document.body.appendChild(textArea);
    textArea.focus();
    textArea.select();
    
    try {
        document.execCommand('copy');
    } catch (err) {
        console.error('Fallback: Unable to copy', err);
    }
    
    document.body.removeChild(textArea);
}

// Function to create the upload icon SVG
function createUploadIcon() {
    // Create a simple upload icon using SVG
    const svgNS = "http://www.w3.org/2000/svg";
    const svg = document.createElementNS(svgNS, "svg");
    svg.setAttribute("width", "64");
    svg.setAttribute("height", "64");
    svg.setAttribute("viewBox", "0 0 24 24");
    svg.setAttribute("fill", "none");
    svg.setAttribute("stroke", "#e7e3d8");
    svg.setAttribute("stroke-width", "2");
    svg.setAttribute("stroke-linecap", "round");
    svg.setAttribute("stroke-linejoin", "round");

    // Arrow pointing down into the chute
    const arrowPath = document.createElementNS(svgNS, "path");
    arrowPath.setAttribute("d", "M12 3v12m0 0l-5-5m5 5l5-5");

    // The mouth of the chute at the bottom
    const linePath = document.createElementNS(svgNS, "path");
    linePath.setAttribute("d", "M4 21h16");
    
    svg.appendChild(arrowPath);
    svg.appendChild(linePath);
    
    // Convert SVG to a data URL
    const serializer = new XMLSerializer();
    const svgStr = serializer.serializeToString(svg);
    const svgURL = 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(svgStr);
    
    // Set the upload icon src
    const uploadIcon = document.querySelector('.upload-icon');
    if (uploadIcon) {
        uploadIcon.src = svgURL;
    }
}
