package sandbox

// PDFPages are some pages of a PDF, as one of their own. They are the file as it is where they are all it has, and where its pages
// cannot be told apart, which leaves Total zero. A file that is no PDF gives no data.
type PDFPages struct {
	Data               []byte
	First, Last, Total int
}

const (
	// PagesAtOnce is how many pages a model gets at most: each costs it the text and the picture of the page.
	PagesAtOnce = 20
	// MaxPDFFile is the largest PDF that pages are taken from.
	MaxPDFFile = 100 << 20
)

// TakePages takes pages of a PDF that take no more bytes than limit. The worker's program brings it.
type TakePages func(path string, first, last int, limit int64) (PDFPages, error)
