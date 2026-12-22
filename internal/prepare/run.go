package prepare

import "fmt"

const help = "pillm prepare pixel-a MODEL_PREFIX [--recall-weights FILE]\npillm prepare ngram\npillm prepare exercises\npillm prepare books [--fetch]\npillm prepare corpus\npillm prepare reference wm|ten|hundred|merged [FP32.safetensors]\npillm prepare quantize ja|wm|ten|hundred|merged [FP32.safetensors]\npillm prepare remap|fold|widen|check-widen [FP32.safetensors]"

func Run(a []string) error {
	if len(a) == 0 || a[0] == "--help" {
		fmt.Println(help)
		return nil
	}
	var err error
	switch {
	case len(a) == 2 && a[0] == "pixel-a":
		err = exportPixelA(a[1], "")
	case len(a) == 4 && a[0] == "pixel-a" && a[2] == "--recall-weights" && a[3] != "":
		err = exportPixelA(a[1], a[3])
	case len(a) == 1 && a[0] == "ngram":
		err = ngrams()
	case len(a) == 1 && a[0] == "exercises":
		err = exercises()
	case a[0] == "books" && (len(a) == 1 || len(a) == 2 && a[1] == "--fetch"):
		err = corpus(true, len(a) == 2)
	case len(a) == 1 && a[0] == "corpus":
		err = corpus(false, false)
	case (a[0] == "quantize" || a[0] == "reference") && (len(a) == 2 || len(a) == 3):
		path := "build/" + a[1] + "/model.safetensors"
		if a[1] == "merged" {
			path = "build/merged/authors/model.safetensors"
		}
		if len(a) == 3 {
			path = a[2]
		}
		if a[0] == "reference" {
			err = reference(a[1], path)
		} else {
			err = quantize(a[1], path)
		}
	case (a[0] == "remap" || a[0] == "check-widen" || a[0] == "fold" || a[0] == "widen") && len(a) <= 2:
		path := "build/hundred/model.safetensors"
		if a[0] == "remap" {
			path = "build/ten/model.safetensors"
		} else if a[0] == "widen" || a[0] == "check-widen" {
			path = "build/hundred/base.safetensors"
		}
		if len(a) == 2 {
			path = a[1]
		}
		if a[0] == "check-widen" {
			err = checkWiden(path)
		} else {
			err = convert(a[0], path)
		}
	default:
		return fmt.Errorf("%s", help)
	}
	if err == nil {
		fmt.Println(a[0], "->", root)
	}
	return err
}
