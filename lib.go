//go:build windows
// +build windows

package evtlog

/*
#cgo windows LDFLAGS: -lwevtapi
#include <windows.h>
#include <winevt.h>
#include <stdlib.h>

typedef struct {
    char **logs;
    size_t count;
    DWORD error;
    char *bookmark;
    BOOL hasMore;
} EventLogResult;

static void freeEventLogResult(EventLogResult *result) {
    if (result == NULL) {
        return;
    }

    if (result->logs != NULL) {
        for (size_t i = 0; i < result->count; ++i) {
            if (result->logs[i] != NULL) {
                free(result->logs[i]);
            }
        }
        free(result->logs);
        result->logs = NULL;
    }

    if (result->bookmark != NULL) {
        free(result->bookmark);
        result->bookmark = NULL;
    }

    result->count = 0;
    result->error = ERROR_SUCCESS;
    result->hasMore = FALSE;
}

static void wideToUTF8(const wchar_t *input, char **output) {
    if (output == NULL) {
        return;
    }

    *output = NULL;
    if (input == NULL) {
        return;
    }

    int size = WideCharToMultiByte(CP_UTF8, 0, input, -1, NULL, 0, NULL, NULL);
    if (size <= 0) {
        return;
    }

    char *buffer = (char *)malloc((size_t)size);
    if (buffer == NULL) {
        return;
    }

    if (WideCharToMultiByte(CP_UTF8, 0, input, -1, buffer, size, NULL, NULL) == 0) {
        free(buffer);
        buffer = NULL;
        return;
    }

    *output = buffer;
}

static char *renderBookmark(EVT_HANDLE hBookmark) {
    if (hBookmark == NULL) {
        return NULL;
    }

    DWORD bufferSize = 0;
    DWORD propertyCount = 0;
    if (!EvtRender(NULL, hBookmark, EvtRenderBookmark, 0, NULL, &bufferSize, &propertyCount)) {
        if (GetLastError() != ERROR_INSUFFICIENT_BUFFER) {
            return NULL;
        }
    }

    LPWSTR xmlW = (LPWSTR)malloc((size_t)bufferSize);
    if (xmlW == NULL) {
        return NULL;
    }

    if (!EvtRender(NULL, hBookmark, EvtRenderBookmark, bufferSize, xmlW, &bufferSize, &propertyCount)) {
        free(xmlW);
        return NULL;
    }

    char *xmlUTF8 = NULL;
    wideToUTF8(xmlW, &xmlUTF8);
    free(xmlW);
    return xmlUTF8;
}

// fromFile != 0 treats channelPath as the path of an exported log file (.evtx) instead of a channel name.
static EventLogResult readChannelEventsWithQuery(const wchar_t *channelPath, const wchar_t *eventQuery, const wchar_t *bookmarkXml, DWORD maxEvents, DWORD direction, DWORD fromFile) {
    EventLogResult result = {0};
    result.error = ERROR_SUCCESS;

    if (channelPath == NULL || channelPath[0] == L'\0' || maxEvents == 0) {
        result.error = ERROR_INVALID_PARAMETER;
        return result;
    }

    EVT_HANDLE hResults = NULL;
    EVT_HANDLE hEvent = NULL;
    EVT_HANDLE hBookmark = NULL;
    EVT_HANDLE events[1] = { NULL };
    ULONG returned = 0;
    DWORD count = 0;

    result.logs = (char **)calloc(maxEvents, sizeof(char *));
    if (result.logs == NULL) {
        result.error = ERROR_NOT_ENOUGH_MEMORY;
        return result;
    }

    hResults = EvtQuery(
        NULL,
        channelPath,
        eventQuery,
        (fromFile ? EvtQueryFilePath : EvtQueryChannelPath) | (direction == 1 ? EvtQueryReverseDirection : 0)
    );

    if (hResults == NULL) {
        result.error = GetLastError();
        freeEventLogResult(&result);
        return result;
    }

    if (bookmarkXml != NULL && bookmarkXml[0] != L'\0') {
        hBookmark = EvtCreateBookmark(bookmarkXml);
        if (hBookmark == NULL) {
            result.error = GetLastError();
            EvtClose(hResults);
            freeEventLogResult(&result);
            return result;
        }

        LONG seekOffset = (direction == 1) ? -1 : 1;
        if (!EvtSeek(hResults, seekOffset, hBookmark, 0, EvtSeekRelativeToBookmark)) {
            result.error = GetLastError();
            EvtClose(hBookmark);
            EvtClose(hResults);
            freeEventLogResult(&result);
            return result;
        }
    } else {
        hBookmark = EvtCreateBookmark(NULL);
        if (hBookmark == NULL) {
            result.error = GetLastError();
            EvtClose(hResults);
            freeEventLogResult(&result);
            return result;
        }
    }

    while (count < maxEvents) {
        events[0] = NULL;
        returned = 0;

        if (!EvtNext(hResults, 1, events, INFINITE, 0, &returned)) {
            DWORD error = GetLastError();
            if (error == ERROR_NO_MORE_ITEMS) {
                break;
            }

            result.error = error;
            EvtClose(hBookmark);
            EvtClose(hResults);
            freeEventLogResult(&result);
            return result;
        }

        if (returned == 0 || events[0] == NULL) {
            break;
        }

        hEvent = events[0];

        DWORD bufferSize = 0;
        DWORD propertyCount = 0;
        if (!EvtRender(NULL, hEvent, EvtRenderEventXml, 0, NULL, &bufferSize, &propertyCount)) {
            DWORD error = GetLastError();
            if (error != ERROR_INSUFFICIENT_BUFFER) {
                result.error = error;
                EvtClose(hEvent);
                EvtClose(hBookmark);
                EvtClose(hResults);
                freeEventLogResult(&result);
                return result;
            }
        }

        LPWSTR xmlW = (LPWSTR)malloc((size_t)bufferSize);
        if (xmlW == NULL) {
            result.error = ERROR_NOT_ENOUGH_MEMORY;
            EvtClose(hEvent);
            EvtClose(hBookmark);
            EvtClose(hResults);
            freeEventLogResult(&result);
            return result;
        }

        if (!EvtRender(NULL, hEvent, EvtRenderEventXml, bufferSize, xmlW, &bufferSize, &propertyCount)) {
            result.error = GetLastError();
            free(xmlW);
            EvtClose(hEvent);
            EvtClose(hBookmark);
            EvtClose(hResults);
            freeEventLogResult(&result);
            return result;
        }

        char *xmlUTF8 = NULL;
        wideToUTF8(xmlW, &xmlUTF8);
        free(xmlW);

        if (xmlUTF8 == NULL) {
            result.error = ERROR_NOT_ENOUGH_MEMORY;
            EvtClose(hEvent);
            EvtClose(hBookmark);
            EvtClose(hResults);
            freeEventLogResult(&result);
            return result;
        }

        result.logs[count] = xmlUTF8;
        if (!EvtUpdateBookmark(hBookmark, hEvent)) {
            result.error = GetLastError();
            EvtClose(hEvent);
            EvtClose(hBookmark);
            EvtClose(hResults);
            freeEventLogResult(&result);
            return result;
        }

        EvtClose(hEvent);
        hEvent = NULL;
        count++;
    }

    result.count = count;

    if (count > 0) {
        result.bookmark = renderBookmark(hBookmark);
        if (result.bookmark == NULL) {
            result.error = ERROR_INSUFFICIENT_BUFFER;
            EvtClose(hBookmark);
            EvtClose(hResults);
            freeEventLogResult(&result);
            return result;
        }

        EVT_HANDLE hNext = NULL;
        ULONG nextReturned = 0;
        if (EvtNext(hResults, 1, &hNext, INFINITE, 0, &nextReturned)) {
            result.hasMore = (nextReturned > 0 && hNext != NULL);
            if (hNext != NULL) {
                EvtClose(hNext);
            }
        } else {
            DWORD error = GetLastError();
            if (error != ERROR_NO_MORE_ITEMS) {
                result.error = error;
                EvtClose(hBookmark);
                EvtClose(hResults);
                freeEventLogResult(&result);
                return result;
            }
        }
    }

    EvtClose(hBookmark);
    EvtClose(hResults);
    return result;
}
*/
import "C"

import (
	"syscall"
	"unsafe"
)

// ReadDirection controls the order in which event log entries are read.
type ReadDirection uint32

const (
	// OLDEST reads events beginning with the oldest entry.
	OLDEST ReadDirection = 0
	// NEWEST reads events beginning with the newest entry.
	NEWEST ReadDirection = 1
)

// EventLogResult holds the event XML strings returned by the Windows event log channel.
type EventLogResult struct {
	Logs     []string
	Count    int
	Error    uint32
	Bookmark string
	HasMore  bool
}

// ReadChannelEvents reads up to maxEvents entries from a Windows event log channel.
// The channel is a channel path, such as: Microsoft-Windows-Kernel-PnP/Configuration.
func ReadChannelEvents(channelPath string, maxEvents uint32) EventLogResult {
	return ReadEvents(channelPath, maxEvents)
}

// ReadChannelEventsDirection reads up to maxEvents entries in OLDEST or NEWEST direction.
// The optional eventQuery can be omitted, or you can provide a filter such as:
// *[System[(EventID=7036)]]
func ReadChannelEventsDirection(channelPath string, maxEvents uint32, direction ReadDirection) EventLogResult {
	return ReadEventsDirection(channelPath, maxEvents, direction)
}

// ReadEvents reads up to maxEvents entries from a Windows event log channel.
// The optional eventQuery can be omitted, or you can provide a filter such as:
// *[System[(EventID=7036)]]
func ReadEvents(channelPath string, maxEvents uint32, eventQuery ...string) EventLogResult {
	return ReadEventsDirection(channelPath, maxEvents, OLDEST, eventQuery...)
}

// ReadEventsDirection reads up to maxEvents entries in OLDEST or NEWEST direction.
// The optional eventQuery can be omitted, or you can provide a filter such as:
// *[System[(EventID=7036)]]
func ReadEventsDirection(channelPath string, maxEvents uint32, direction ReadDirection, eventQuery ...string) EventLogResult {
	query := ""
	if len(eventQuery) > 0 {
		query = eventQuery[0]
	}

	utf16Path, err := syscall.UTF16PtrFromString(channelPath)
	if err != nil || utf16Path == nil {
		return EventLogResult{Error: uint32(C.ERROR_INVALID_PARAMETER)}
	}

	var utf16Query *uint16
	if query != "" {
		utf16Query, err = syscall.UTF16PtrFromString(query)
		if err != nil || utf16Query == nil {
			return EventLogResult{Error: uint32(C.ERROR_INVALID_PARAMETER)}
		}
	}

	cDirection := C.DWORD(0)
	if direction == NEWEST {
		cDirection = C.DWORD(1)
	}

	cResult := C.readChannelEventsWithQuery(
		(*C.wchar_t)(unsafe.Pointer(utf16Path)),
		(*C.wchar_t)(unsafe.Pointer(utf16Query)),
		nil,
		C.DWORD(maxEvents),
		cDirection,
		C.DWORD(0),
	)

	result := EventLogResult{
		Count: int(cResult.count),
		Error: uint32(cResult.error),
	}

	if cResult.logs != nil && cResult.count > 0 {
		logs := make([]string, 0, int(cResult.count))
		slice := (*[1 << 30]*C.char)(unsafe.Pointer(cResult.logs))[:int(cResult.count):int(cResult.count)]
		for _, s := range slice {
			if s != nil {
				logs = append(logs, C.GoString(s))
			}
		}
		result.Logs = logs
	}

	if cResult.bookmark != nil {
		result.Bookmark = C.GoString((*C.char)(unsafe.Pointer(cResult.bookmark)))
	}
	result.HasMore = cResult.hasMore != 0

	C.freeEventLogResult(&cResult)
	return result
}

// ReadChannelEventsPaginated reads a paginated set of entries from a Windows event log channel.
// The channel is a channel path, such as: Microsoft-Windows-Kernel-PnP/Configuration.
// The bookmark is used to retrieve the next page of results. Pass an empty string for the first page.
func ReadChannelEventsPaginated(channelPath, bookmark string, maxEvents uint32) EventLogResult {
	return ReadEventsPage(channelPath, maxEvents, bookmark)
}

// ReadChannelEventsPaginatedDirection reads a page in OLDEST or NEWEST direction.
// Pass an empty bookmark to start with the first page. eventQuery is optional.
func ReadChannelEventsPaginatedDirection(channelPath, bookmark string, maxEvents uint32, direction ReadDirection) EventLogResult {
	return ReadEventsPageDirection(channelPath, maxEvents, bookmark, direction)
}

// ReadEventsPage reads one page of events oldest-first and returns a bookmark for the next page.
// Pass an empty bookmark to start with the first page. eventQuery is optional.
func ReadEventsPage(channelPath string, maxEvents uint32, bookmark string, eventQuery ...string) EventLogResult {
	return ReadEventsPageDirection(channelPath, maxEvents, bookmark, OLDEST, eventQuery...)
}

// ReadEventsPageDirection reads one page in OLDEST or NEWEST direction.
// Pass an empty bookmark to start with the first page. eventQuery is optional.
func ReadEventsPageDirection(channelPath string, maxEvents uint32, bookmark string, direction ReadDirection, eventQuery ...string) EventLogResult {
	return readEventsPage(channelPath, false, maxEvents, bookmark, direction, eventQuery...)
}

// ReadFileEventsPage reads one page of events from an exported event log file (.evtx), in OLDEST
// or NEWEST direction, and returns a bookmark for the next page. filePath must be an absolute
// path. Pass an empty bookmark to start with the first page. eventQuery is optional.
func ReadFileEventsPage(filePath string, maxEvents uint32, bookmark string, direction ReadDirection, eventQuery ...string) EventLogResult {
	return readEventsPage(filePath, true, maxEvents, bookmark, direction, eventQuery...)
}

func readEventsPage(channelPath string, fromFile bool, maxEvents uint32, bookmark string, direction ReadDirection, eventQuery ...string) EventLogResult {
	query := ""
	if len(eventQuery) > 0 {
		query = eventQuery[0]
	}

	utf16Path, err := syscall.UTF16PtrFromString(channelPath)
	if err != nil || utf16Path == nil {
		return EventLogResult{Error: uint32(C.ERROR_INVALID_PARAMETER)}
	}

	var utf16Query *uint16
	if query != "" {
		utf16Query, err = syscall.UTF16PtrFromString(query)
		if err != nil || utf16Query == nil {
			return EventLogResult{Error: uint32(C.ERROR_INVALID_PARAMETER)}
		}
	}

	var utf16Bookmark *uint16
	if bookmark != "" {
		utf16Bookmark, err = syscall.UTF16PtrFromString(bookmark)
		if err != nil || utf16Bookmark == nil {
			return EventLogResult{Error: uint32(C.ERROR_INVALID_PARAMETER)}
		}
	}

	cDirection := C.DWORD(0)
	if direction == NEWEST {
		cDirection = C.DWORD(1)
	}

	cFromFile := C.DWORD(0)
	if fromFile {
		cFromFile = C.DWORD(1)
	}

	cResult := C.readChannelEventsWithQuery(
		(*C.wchar_t)(unsafe.Pointer(utf16Path)),
		(*C.wchar_t)(unsafe.Pointer(utf16Query)),
		(*C.wchar_t)(unsafe.Pointer(utf16Bookmark)),
		C.DWORD(maxEvents),
		cDirection,
		cFromFile,
	)

	result := EventLogResult{
		Count: int(cResult.count),
		Error: uint32(cResult.error),
	}

	if cResult.logs != nil && cResult.count > 0 {
		logs := make([]string, 0, int(cResult.count))
		slice := (*[1 << 30]*C.char)(unsafe.Pointer(cResult.logs))[:int(cResult.count):int(cResult.count)]
		for _, s := range slice {
			if s != nil {
				logs = append(logs, C.GoString(s))
			}
		}
		result.Logs = logs
	}

	if cResult.bookmark != nil {
		result.Bookmark = C.GoString((*C.char)(unsafe.Pointer(cResult.bookmark)))
	}
	result.HasMore = cResult.hasMore != 0

	C.freeEventLogResult(&cResult)
	return result
}
